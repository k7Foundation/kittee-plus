package main

import (
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"log"
	"net"
	"net/smtp"
	"net/url"
	"strings"
)

// SMTPConfig holds the Brevo/SMTP settings read from variba.plist.
type SMTPConfig struct {
	Host      string
	Port      string
	User      string
	Pass      string
	FromName  string
	FromEmail string
}

// Неблокирующая отправка: регистрация не ждёт SMTP, очередность ограничена.
var mailSemaphore = make(chan struct{}, 8)

func smtpConfigured(cfg SMTPConfig) bool {
	return cfg.Host != "" && cfg.User != "" && cfg.Pass != "" && cfg.FromEmail != ""
}

func sendVerificationMailAsync(cfg SMTPConfig, verifyURL, to, token, code string) {
	if !smtpConfigured(cfg) {
		// SMTP не настроен (режим «без почты») — письмо не отправляем.
		return
	}
	select {
	case mailSemaphore <- struct{}{}:
	default:
		log.Printf("mail queue is full, skipping verification for %s", to)
		return
	}
	go func() {
		defer func() {
			<-mailSemaphore
			if r := recover(); r != nil {
				log.Printf("mail panic for %s: %v", to, r)
			}
		}()
		if err := sendVerificationMail(cfg, verifyURL, to, token, code); err != nil {
			log.Printf("verification mail to %s: %v", to, err)
		}
	}()
}

func verificationEmailBody(code, verifyURL, to, token string) string {
	webLink := strings.TrimRight(verifyURL, "/") + "?token=" + url.QueryEscape(token)
	deepLink := "kitteeplus://verify?token=" + url.QueryEscape(token) +
		"&code=" + url.QueryEscape(code) +
		"&email=" + url.QueryEscape(to)
	return "Добро пожаловать в Kittee Plus!\n\n" +
		"Код подтверждения: " + code + "\n" +
		"Код действует 10 минут. Введите его в приложении.\n\n" +
		"Или откройте ссылку, чтобы подтвердить почту:\n" + webLink + "\n" +
		"В приложении: " + deepLink + "\n\n" +
		"Если вы не регистрировались в Kittee Plus — просто проигнорируйте это письмо.\n"
}

func sendVerificationMail(cfg SMTPConfig, verifyURL, to, token, code string) error {
	subject := "Kittee Plus — подтверждение электронной почты"
	body := verificationEmailBody(code, verifyURL, to, token)
	return sendSMTP(cfg, to, subject, body)
}

func sendSMTP(cfg SMTPConfig, to, subject, body string) error {
	if cfg.Host == "" || cfg.User == "" || cfg.Pass == "" || cfg.FromEmail == "" {
		return fmt.Errorf("SMTP is not configured")
	}
	port := cfg.Port
	if port == "" {
		port = "587"
	}
	addr := net.JoinHostPort(cfg.Host, port)

	var client *smtp.Client
	if port == "465" {
		conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12})
		if err != nil {
			return err
		}
		client, err = smtp.NewClient(conn, cfg.Host)
		if err != nil {
			conn.Close()
			return err
		}
	} else {
		conn, err := net.Dial("tcp", addr)
		if err != nil {
			return err
		}
		client, err = smtp.NewClient(conn, cfg.Host)
		if err != nil {
			conn.Close()
			return err
		}
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
				client.Close()
				return err
			}
		}
	}
	defer client.Close()

	if ok, _ := client.Extension("AUTH"); ok {
		if err := client.Auth(smtp.PlainAuth("", cfg.User, cfg.Pass, cfg.Host)); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(cfg.FromEmail); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	from := cfg.FromEmail
	if cfg.FromName != "" {
		from = encodeHeader(cfg.FromName) + " <" + cfg.FromEmail + ">"
	}
	headers := []string{
		"From: " + from,
		"To: " + to,
		"Subject: " + encodeHeader(subject),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: 8bit",
	}
	message := strings.Join(headers, "\r\n") + "\r\n\r\n" +
		strings.ReplaceAll(body, "\n", "\r\n") + "\r\n"
	if _, err := w.Write([]byte(message)); err != nil {
		w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func encodeHeader(s string) string {
	return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
}
