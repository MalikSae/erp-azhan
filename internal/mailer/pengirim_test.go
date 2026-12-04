package mailer

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
)

// smtpPalsu menerima satu email tanpa TLS/AUTH dan mencatat argumen MAIL FROM serta header From.
func smtpPalsu(t *testing.T) (port string, hasil chan [2]string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	hasil = make(chan [2]string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		tulis := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		tulis("220 palsu")
		var mailFrom, headerFrom string
		for {
			baris, err := r.ReadString('\n')
			if err != nil {
				return
			}
			baris = strings.TrimRight(baris, "\r\n")
			perintah := strings.ToUpper(baris)
			switch {
			case strings.HasPrefix(perintah, "EHLO"), strings.HasPrefix(perintah, "HELO"):
				tulis("250 palsu")
			case strings.HasPrefix(perintah, "MAIL FROM:"):
				mailFrom = baris[len("MAIL FROM:"):]
				// Server sungguhan (Brevo) menolak argumen yang bukan <alamat>.
				if strings.Count(mailFrom, "<") != 1 || strings.Contains(mailFrom, " ") {
					tulis("501 5.5.2 Was expecting MAIL arg syntax of FROM:<address>")
					continue
				}
				tulis("250 ok")
			case strings.HasPrefix(perintah, "RCPT TO:"):
				tulis("250 ok")
			case perintah == "DATA":
				tulis("354 lanjut")
				for {
					l, err := r.ReadString('\n')
					if err != nil {
						return
					}
					l = strings.TrimRight(l, "\r\n")
					if l == "." {
						break
					}
					if strings.HasPrefix(l, "From: ") && headerFrom == "" {
						headerFrom = l[len("From: "):]
					}
				}
				tulis("250 diterima")
				hasil <- [2]string{mailFrom, headerFrom}
			case perintah == "QUIT":
				tulis("221 bye")
				return
			default:
				tulis("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).AddrPort().String()[len("127.0.0.1:"):], hasil
}

func TestSMTPSenderAmplopAlamatPolosHeaderTetapBernama(t *testing.T) {
	port, hasil := smtpPalsu(t)
	s := &SMTPSender{Host: "127.0.0.1", Port: port, From: "Hana Tours <noreply@hanatours.co.id>"}
	if err := s.Send(context.Background(), Message{To: "budi@example.com", Subject: "Uji", Text: "Halo"}); err != nil {
		t.Fatalf("kirim gagal: %v", err)
	}
	got := <-hasil
	if got[0] != "<noreply@hanatours.co.id>" {
		t.Fatalf("MAIL FROM = %q, mau <noreply@hanatours.co.id>", got[0])
	}
	if !strings.Contains(got[1], "Hana Tours") || !strings.Contains(got[1], "<noreply@hanatours.co.id>") {
		t.Fatalf("header From = %q, nama pengirim harus tetap ada", got[1])
	}
}

func TestSMTPSenderAlamatPolosTetapJalan(t *testing.T) {
	port, hasil := smtpPalsu(t)
	s := &SMTPSender{Host: "127.0.0.1", Port: port, From: "noreply@hanatours.co.id"}
	if err := s.Send(context.Background(), Message{To: "budi@example.com", Subject: "Uji", Text: "Halo"}); err != nil {
		t.Fatalf("kirim gagal: %v", err)
	}
	if got := <-hasil; got[0] != "<noreply@hanatours.co.id>" || !strings.Contains(got[1], "noreply@hanatours.co.id") {
		t.Fatalf("MAIL FROM/From = %q", got)
	}
}

func TestSMTPSenderPengirimTidakSahDitolak(t *testing.T) {
	s := &SMTPSender{Host: "127.0.0.1", Port: "1", From: "Hana Tours"}
	if err := s.Send(context.Background(), Message{To: "budi@example.com", Subject: "x", Text: "y"}); err == nil {
		t.Fatal("SMTP_FROM tanpa alamat email harus ditolak")
	}
}
