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
	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/jmapmail"
	"github.com/monperrus/jmap-proxy-go/internal/jmapserver"
	"github.com/monperrus/jmap-proxy-go/internal/smtpsync"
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
	case "token":
		cmdToken(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  jmap-proxy-go serve [flags]
  jmap-proxy-go account set [flags]   (reads password from stdin)
  jmap-proxy-go account list|delete [flags]
  jmap-proxy-go token create|list|revoke [flags]`)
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
	tlsCert := fs.String("tls-cert", "", "TLS certificate PEM file (requires -tls-key)")
	tlsKey := fs.String("tls-key", "", "TLS private-key PEM file (requires -tls-cert)")
	dbPath := fs.String("db", filepath.Join(defaultDataDir(), "jmap-proxy.db"), "sqlite database path")
	keyPath := fs.String("master-key-file", filepath.Join(defaultDataDir(), "master.key"), "AES-256-GCM master key file (base64, generated if absent)")
	autoProvisionHost := fs.String("auto-provision-host", "", "if set, an unknown email is auto-registered on first login that authenticates against this IMAP+SMTP host (993/ssl, 465/ssl)")
	tokenIdleDays := fs.Int("token-idle-days", 90, "delete bearer tokens unused for this many days (0 = never expire)")
	disableBasic := fs.Bool("disable-basic-auth", false, "refuse Basic auth (mailbox password) and accept only bearer tokens")
	trustXFF := fs.Bool("trust-forwarded-for", false, "rate-limit by the last X-Forwarded-For entry (only behind a reverse proxy that always sets it)")
	authFailMax := fs.Int("auth-fail-max", 20, "failed auth attempts per IP per 15 minutes before 429 (0 = off)")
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

	auth := &accountAuthenticator{store: db, creds: creds, autoProvisionHost: *autoProvisionHost}
	backend := &imapBackend{store: db, creds: creds}

	router := jmapserver.NewRouter()
	jmapserver.RegisterCoreMethods(router)
	jmapmail.RegisterMailboxMethods(router)
	jmapmail.RegisterEmailMethods(router)
	jmapmail.RegisterIdentityMethods(router)
	jmapmail.RegisterEmailSubmissionMethods(router)
	jmapmail.RegisterQuotaMethods(router)

	srv := &jmapserver.Server{
		Router:  router,
		Auth:    auth,
		BaseURL: *baseURL,

		Tokens:            &tokenAuthenticator{store: db, idleDays: *tokenIdleDays},
		DisableBasicAuth:  *disableBasic,
		TrustForwardedFor: *trustXFF,
		AuthFailMax:       *authFailMax,

		SessionState: func(accountID string) string {
			state, err := backend.sessionState(accountID)
			if err != nil {
				log.Printf("session state for %s: %v", accountID, err)
				return "0"
			}
			return state
		},
		PrepareContext: backend.prepareContext,
		Blobs: &jmapmail.BlobBackend{
			Store: db,
			Connect: func(ctx context.Context, accountID string) (*imapsync.Conn, error) {
				return backend.connect(ctx, accountID)
			},
		},
		States: &stateBackend{store: db, backend: backend},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/jmap", srv.WellKnownHandler())
	mux.HandleFunc("/session", srv.SessionHandler())
	mux.HandleFunc("/jmap", srv.JMAPHandler())
	mux.HandleFunc("POST /upload/{accountId}", srv.UploadHandler(50_000_000))
	mux.HandleFunc("GET /download/{accountId}/{blobId}/{name}", srv.DownloadHandler())
	mux.HandleFunc("GET /eventsource", srv.EventSourceHandler())

	if (*tlsCert == "") != (*tlsKey == "") {
		log.Fatal("both -tls-cert and -tls-key must be set together")
	}
	log.Printf("listening on %s (base url %s)", *addr, *baseURL)
	handler := jmapserver.CORSMiddleware(mux)
	if *tlsCert != "" {
		log.Fatal(http.ListenAndServeTLS(*addr, *tlsCert, *tlsKey, handler))
	}
	log.Fatal(http.ListenAndServe(*addr, handler))
}

// tokenAuthenticator implements jmapserver.TokenAuthenticator on the tokens
// table.
type tokenAuthenticator struct {
	store    *store.Store
	idleDays int
}

func (a *tokenAuthenticator) AuthenticateToken(ctx context.Context, token, clientIP string) (string, string, bool, error) {
	t, err := a.store.LookupToken(ctx, token, clientIP, a.idleDays)
	if err == store.ErrNotFound {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return t.Account, t.Scope, true, nil
}

type accountAuthenticator struct {
	store *store.Store
	creds *credentials.Store
	// autoProvisionHost, if non-empty, is the IMAP+SMTP host that an unknown
	// email is verified and registered against on first login (993/ssl for
	// IMAP, 465/ssl for SMTP). Every account on a given jmap-proxy-go
	// deployment lives behind the same mail server, so one host covers all
	// domains rather than deriving one per email domain.
	autoProvisionHost string
}

func (a *accountAuthenticator) Authenticate(ctx context.Context, username, password string) (bool, error) {
	acct, err := a.store.GetAccount(ctx, username)
	if err != nil {
		if err == store.ErrNotFound {
			return a.autoProvision(ctx, username, password)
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

// autoProvision registers username on first login that presents a password
// valid against autoProvisionHost's IMAP server. Disabled (returns false,
// nil) when autoProvisionHost is unset.
func (a *accountAuthenticator) autoProvision(ctx context.Context, username, password string) (bool, error) {
	if a.autoProvisionHost == "" {
		return false, nil
	}

	conn, err := imapsync.Connect(a.autoProvisionHost, 993, imapsync.SecuritySSL, username, password)
	if err != nil {
		return false, nil
	}
	conn.Close()

	encrypted, err := a.creds.Encrypt(password)
	if err != nil {
		return false, err
	}
	err = a.store.UpsertAccount(ctx, &store.Account{
		Email:             username,
		LoginUser:         username,
		IMAPHost:          a.autoProvisionHost,
		IMAPPort:          993,
		IMAPSecurity:      string(imapsync.SecuritySSL),
		SMTPHost:          a.autoProvisionHost,
		SMTPPort:          465,
		SMTPSecurity:      string(imapsync.SecuritySSL),
		EncryptedPassword: encrypted,
	})
	if err != nil {
		return false, err
	}
	log.Printf("auto-provisioned account %s against %s", username, a.autoProvisionHost)
	return true, nil
}

// imapBackend connects the JMAP layer to the account's IMAP server: one
// connection per HTTP request, attached to the request's CallContext.
type imapBackend struct {
	store *store.Store
	creds *credentials.Store
}

func (b *imapBackend) connect(ctx context.Context, email string) (*imapsync.Conn, error) {
	acct, err := b.store.GetAccount(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("look up account: %w", err)
	}
	password, err := b.creds.Decrypt(acct.EncryptedPassword)
	if err != nil {
		return nil, fmt.Errorf("decrypt password: %w", err)
	}
	return imapsync.Connect(acct.IMAPHost, acct.IMAPPort, imapsync.Security(acct.IMAPSecurity), acct.LoginUser, password)
}

func (b *imapBackend) prepareContext(ctx *jmapserver.CallContext) (func(), error) {
	conn, err := b.connect(context.Background(), ctx.AccountID)
	if err != nil {
		return nil, fmt.Errorf("connect to IMAP backend: %w", err)
	}
	jmapmail.WithConn(ctx.Values, conn)
	jmapmail.WithStore(ctx.Values, b.store)
	jmapmail.WithSender(ctx.Values, &smtpBackend{store: b.store, creds: b.creds})
	return func() { conn.Close() }, nil
}

func (b *imapBackend) sessionState(email string) (string, error) {
	conn, err := b.connect(context.Background(), email)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return jmapmail.ComputeState(conn)
}

// smtpBackend implements jmapmail.EmailSender.
type smtpBackend struct {
	store *store.Store
	creds *credentials.Store
}

func (b *smtpBackend) Send(ctx context.Context, accountID, mailFrom string, rcptTo []string, raw []byte) error {
	acct, err := b.store.GetAccount(ctx, accountID)
	if err != nil {
		return fmt.Errorf("look up account: %w", err)
	}
	password, err := b.creds.Decrypt(acct.EncryptedPassword)
	if err != nil {
		return fmt.Errorf("decrypt password: %w", err)
	}
	return smtpsync.Send(acct.SMTPHost, acct.SMTPPort, smtpsync.Security(acct.SMTPSecurity), acct.LoginUser, password, mailFrom, rcptTo, raw)
}

// stateBackend implements jmapserver.StateProvider for GET /eventsource.
// Each poll opens and closes its own IMAP connection (see imapBackend.connect)
// rather than holding one open for the lifetime of the SSE stream.
type stateBackend struct {
	store   *store.Store
	backend *imapBackend
}

func (b *stateBackend) AccountStates(ctx context.Context, accountID string, types []string) (map[string]string, error) {
	want := func(t string) bool {
		for _, x := range types {
			if x == "*" || x == t {
				return true
			}
		}
		return false
	}

	result := map[string]string{}
	if want("EmailSubmission") {
		state, err := jmapmail.ComputeSubmissionState(b.store, accountID)
		if err != nil {
			return nil, fmt.Errorf("compute EmailSubmission state: %w", err)
		}
		result["EmailSubmission"] = state
	}
	if !want("Mailbox") && !want("Email") && !want("Thread") {
		return result, nil
	}

	conn, err := b.backend.connect(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("connect to IMAP backend: %w", err)
	}
	defer conn.Close()

	if want("Mailbox") {
		state, err := jmapmail.ComputeState(conn)
		if err != nil {
			return nil, fmt.Errorf("compute Mailbox state: %w", err)
		}
		result["Mailbox"] = state
	}
	if want("Email") || want("Thread") {
		state, err := jmapmail.ComputeEmailState(conn)
		if err != nil {
			return nil, fmt.Errorf("compute Email state: %w", err)
		}
		if want("Email") {
			result["Email"] = state
		}
		if want("Thread") {
			result["Thread"] = state
		}
	}
	return result, nil
}

func cmdAccount(args []string) {
	if len(args) >= 1 && (args[0] == "list" || args[0] == "delete") {
		cmdAccountAdmin(args[0], args[1:])
		return
	}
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

func cmdAccountAdmin(sub string, args []string) {
	fs := flag.NewFlagSet("account "+sub, flag.ExitOnError)
	dbPath := fs.String("db", filepath.Join(defaultDataDir(), "jmap-proxy.db"), "sqlite database path")
	email := fs.String("email", "", "account email (required for delete)")
	fs.Parse(args)
	db, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	switch sub {
	case "list":
		accts, err := db.ListAccounts(ctx)
		if err != nil {
			log.Fatalf("list accounts: %v", err)
		}
		for _, a := range accts {
			fmt.Printf("%s\timap=%s:%d/%s\tsmtp=%s:%d/%s\tlogin=%s\n", a.Email,
				a.IMAPHost, a.IMAPPort, a.IMAPSecurity, a.SMTPHost, a.SMTPPort, a.SMTPSecurity, a.LoginUser)
		}
	case "delete":
		if *email == "" {
			fmt.Fprintln(os.Stderr, "account delete: -email is required")
			os.Exit(2)
		}
		ok, err := db.DeleteAccount(ctx, *email)
		if err != nil {
			log.Fatalf("delete account: %v", err)
		}
		if !ok {
			log.Fatalf("no such account %s", *email)
		}
		fmt.Printf("account %s deleted (tokens and cached state removed)\n", *email)
	}
}

func cmdToken(args []string) {
	if len(args) < 1 {
		usage()
		os.Exit(2)
	}
	sub := args[0]
	fs := flag.NewFlagSet("token "+sub, flag.ExitOnError)
	dbPath := fs.String("db", filepath.Join(defaultDataDir(), "jmap-proxy.db"), "sqlite database path")
	account := fs.String("account", "", "account email")
	scope := fs.String("scope", "ro", "token scope: ro (read methods only) or rw")
	label := fs.String("label", "", "free-form label, e.g. the client using the token")
	id := fs.Int64("id", 0, "token id (from token list)")
	fs.Parse(args[1:])

	db, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer db.Close()
	ctx := context.Background()

	switch sub {
	case "create":
		if *account == "" {
			fmt.Fprintln(os.Stderr, "token create: -account is required")
			os.Exit(2)
		}
		token, tid, err := db.CreateToken(ctx, *account, *scope, *label)
		if err != nil {
			log.Fatalf("create token: %v", err)
		}
		fmt.Fprintf(os.Stderr, "token %d created for %s (scope %s). It is shown once; store it now.\n", tid, *account, *scope)
		fmt.Println(token)
	case "list":
		toks, err := db.ListTokens(ctx, *account)
		if err != nil {
			log.Fatalf("list tokens: %v", err)
		}
		for _, t := range toks {
			used := "never"
			if t.LastUsed != nil {
				used = t.LastUsed.Format("2006-01-02T15:04:05Z")
			}
			fmt.Printf("%d\t%s\t%s\tlabel=%q\tcreated=%s\tlast_used=%s\tlast_ip=%s\n",
				t.ID, t.Account, t.Scope, t.Label, t.CreatedAt.Format("2006-01-02"), used, t.LastIP)
		}
	case "revoke":
		switch {
		case *id != 0:
			ok, err := db.RevokeToken(ctx, *id)
			if err != nil {
				log.Fatalf("revoke token: %v", err)
			}
			if !ok {
				log.Fatalf("no such token %d", *id)
			}
			fmt.Printf("token %d revoked\n", *id)
		case *account != "":
			n, err := db.RevokeAccountTokens(ctx, *account)
			if err != nil {
				log.Fatalf("revoke tokens: %v", err)
			}
			fmt.Printf("%d token(s) revoked for %s\n", n, *account)
		default:
			fmt.Fprintln(os.Stderr, "token revoke: -id or -account is required")
			os.Exit(2)
		}
	default:
		usage()
		os.Exit(2)
	}
}
