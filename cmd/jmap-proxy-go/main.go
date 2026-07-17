// Command jmap-proxy-go serves JMAP (RFC 8620/8621) over an IMAP+SMTP
// backend. See README.md for the milestone-by-milestone scope.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/monperrus/jmap-proxy-go/internal/credentials"
	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
	"github.com/monperrus/jmap-proxy-go/internal/store"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "serve":
		cmdServe(os.Args[2:])
	case "account":
		cmdAccount(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  jmap-proxy-go serve [flags]
  jmap-proxy-go account set [flags]   (reads password from stdin)`)
}

func defaultDataDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "."
	}
	return filepath.Join(dir, "jmap-proxy-go")
}

// loadOrCreateMasterKey reads a base64-encoded 32-byte key from path,
// generating and persisting one (mode 0600) if it doesn't exist yet.
func loadOrCreateMasterKey(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		key, err := base64.StdEncoding.DecodeString(string(trimNewline(data)))
		if err != nil {
			return nil, fmt.Errorf("master key file %s: %w", path, err)
		}
		return key, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	encoded := base64.StdEncoding.EncodeToString(key)
	if err := os.WriteFile(path, []byte(encoded+"\n"), 0600); err != nil {
		return nil, err
	}
	log.Printf("generated new master key at %s", path)
	return key, nil
}

func trimNewline(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}

func cmdServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":9000", "listen address")
	baseURL := fs.String("base-url", "http://localhost:9000", "external base URL used in the session object")
	dbPath := fs.String("db", filepath.Join(defaultDataDir(), "jmap-proxy.db"), "sqlite database path")
	keyPath := fs.String("master-key-file", filepath.Join(defaultDataDir(), "master.key"), "AES-256-GCM master key file (base64, generated if absent)")
	fs.Parse(args)

	masterKey, err := loadOrCreateMasterKey(*keyPath)
	if err != nil {
		log.Fatalf("master key: %v", err)
	}
	creds, err := credentials.NewStore(masterKey)
	if err != nil {
		log.Fatalf("credentials store: %v", err)
	}

	db, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer db.Close()

	auth := &accountAuthenticator{store: db, creds: creds}

	router := jmapserver.NewRouter()
	jmapserver.RegisterCoreMethods(router)

	srv := &jmapserver.Server{
		Router:  router,
		Auth:    auth,
		BaseURL: *baseURL,
		SessionState: func(accountID string) string {
			// TODO(M1): derive from IMAP UIDVALIDITY/HIGHESTMODSEQ once the
			// sync engine exists; a constant is RFC-valid but never
			// invalidates client caches.
			return "1"
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/jmap", srv.WellKnownHandler())
	mux.HandleFunc("/session", srv.SessionHandler())
	mux.HandleFunc("/jmap", srv.JMAPHandler())

	log.Printf("listening on %s (base url %s)", *addr, *baseURL)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

type accountAuthenticator struct {
	store *store.Store
	creds *credentials.Store
}

func (a *accountAuthenticator) Authenticate(ctx context.Context, username, password string) (bool, error) {
	acct, err := a.store.GetAccount(ctx, username)
	if err != nil {
		if err == store.ErrNotFound {
			return false, nil
		}
		return false, err
	}
	// Decrypt before compare - see internal/credentials doc comment and
	// jmap-perl PR #64.
	actual, err := a.creds.Decrypt(acct.EncryptedPassword)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare([]byte(actual), []byte(password)) == 1, nil
}

func cmdAccount(args []string) {
	if len(args) < 1 || args[0] != "set" {
		usage()
		os.Exit(2)
	}
	fs := flag.NewFlagSet("account set", flag.ExitOnError)
	email := fs.String("email", "", "JMAP username / account email (required)")
	loginUser := fs.String("login-user", "", "IMAP login user, defaults to -email")
	imapHost := fs.String("imap-host", "", "IMAP host (required)")
	imapPort := fs.Int("imap-port", 993, "IMAP port")
	imapSecurity := fs.String("imap-security", "ssl", "IMAP transport security: ssl|starttls|none")
	smtpHost := fs.String("smtp-host", "", "SMTP host (required)")
	smtpPort := fs.Int("smtp-port", 465, "SMTP port")
	smtpSecurity := fs.String("smtp-security", "ssl", "SMTP transport security: ssl|starttls|none")
	dbPath := fs.String("db", filepath.Join(defaultDataDir(), "jmap-proxy.db"), "sqlite database path")
	keyPath := fs.String("master-key-file", filepath.Join(defaultDataDir(), "master.key"), "AES-256-GCM master key file (base64, generated if absent)")
	fs.Parse(args[1:])

	if *email == "" || *imapHost == "" || *smtpHost == "" {
		fmt.Fprintln(os.Stderr, "account set: -email, -imap-host, and -smtp-host are required")
		os.Exit(2)
	}
	if *loginUser == "" {
		*loginUser = *email
	}

	fmt.Fprintln(os.Stderr, "reading password from stdin...")
	passwordBytes, err := io.ReadAll(os.Stdin)
	if err != nil {
		log.Fatalf("read password from stdin: %v", err)
	}
	password := string(trimNewline(passwordBytes))
	if password == "" {
		log.Fatal("empty password read from stdin")
	}

	masterKey, err := loadOrCreateMasterKey(*keyPath)
	if err != nil {
		log.Fatalf("master key: %v", err)
	}
	creds, err := credentials.NewStore(masterKey)
	if err != nil {
		log.Fatalf("credentials store: %v", err)
	}
	encrypted, err := creds.Encrypt(password)
	if err != nil {
		log.Fatalf("encrypt password: %v", err)
	}

	db, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer db.Close()

	err = db.UpsertAccount(context.Background(), &store.Account{
		Email:             *email,
		LoginUser:         *loginUser,
		IMAPHost:          *imapHost,
		IMAPPort:          *imapPort,
		IMAPSecurity:      *imapSecurity,
		SMTPHost:          *smtpHost,
		SMTPPort:          *smtpPort,
		SMTPSecurity:      *smtpSecurity,
		EncryptedPassword: encrypted,
	})
	if err != nil {
		log.Fatalf("save account: %v", err)
	}
	fmt.Printf("account %s saved to %s\n", *email, *dbPath)
}
