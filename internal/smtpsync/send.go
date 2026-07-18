// Package smtpsync implements SMTP submission for EmailSubmission/set: dial,
// authenticate, and hand a raw RFC 5322 message to the account's SMTP
// backend for delivery.
package smtpsync

import (
	"crypto/tls"
	"fmt"
	"net/smtp"
)

// Security is the SMTP transport security mode, matching
// internal/store.Account.SMTPSecurity.
type Security string

const (
	SecuritySSL      Security = "ssl"
	SecurityStartTLS Security = "starttls"
	SecurityNone     Security = "none"
)

// Send submits raw (a full RFC 5322 message) via SMTP AUTH PLAIN, MAIL
// FROM mailFrom, RCPT TO each of rcptTo.
func Send(host string, port int, security Security, username, password, mailFrom string, rcptTo []string, raw []byte) error {
	addr := fmt.Sprintf("%s:%d", host, port)

	var client *smtp.Client
	var err error
	switch security {
	case SecuritySSL:
		conn, derr := tls.Dial("tcp", addr, &tls.Config{ServerName: host})
		if derr != nil {
			return fmt.Errorf("dial %s: %w", addr, derr)
		}
		client, err = smtp.NewClient(conn, host)
	case SecurityStartTLS:
		client, err = smtp.Dial(addr)
		if err == nil {
			err = client.StartTLS(&tls.Config{ServerName: host})
		}
	case SecurityNone:
		client, err = smtp.Dial(addr)
	default:
		return fmt.Errorf("unknown SMTP security mode %q", security)
	}
	if err != nil {
		return fmt.Errorf("connect to %s: %w", addr, err)
	}
	defer client.Close()

	if err := client.Auth(smtp.PlainAuth("", username, password, host)); err != nil {
		return fmt.Errorf("auth: %w", err)
	}
	if err := client.Mail(mailFrom); err != nil {
		return fmt.Errorf("MAIL FROM %s: %w", mailFrom, err)
	}
	for _, rcpt := range rcptTo {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("RCPT TO %s: %w", rcpt, err)
		}
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("DATA: %w", err)
	}
	if _, err := w.Write(raw); err != nil {
		w.Close()
		return fmt.Errorf("write message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("finish DATA: %w", err)
	}

	return client.Quit()
}
