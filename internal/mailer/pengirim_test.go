package mailer

import (
	"bufio"
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

type kirimanSMTP struct {
	mailFrom, headerFrom string
}

// smtpPalsu menerima satu email tanpa TLS/AUTH dan mencatat argumen MAIL FROM serta header From.
func smtpPalsu(t *testing.T) (port string, hasil chan kirimanSMTP) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	hasil = make(chan kirimanSMTP, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		tulis := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		tulis("220 palsu")
		var k kirimanSMTP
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
				k.mailFrom = baris[len("MAIL FROM:"):]
				// Server sungguhan (Brevo) menolak argumen yang bukan <alamat>.
				if strings.Count(k.mailFrom, "<") != 1 || strings.Contains(k.mailFrom, " ") {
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
					if strings.HasPrefix(l, "From: ") && k.headerFrom == "" {
						k.headerFrom = l[len("From: "):]
					}
				}
				tulis("250 diterima")
				hasil <- k
			case perintah == "QUIT":
				tulis("221 bye")
				return
			default:
				tulis("250 ok")
			}
		}
	}()
	return strconv.Itoa(ln.Addr().(*net.TCPAddr).Port), hasil
}

func tungguKiriman(t *testing.T, hasil chan kirimanSMTP) kirimanSMTP {
	t.Helper()
	select {
	case k := <-hasil:
		return k
	case <-time.After(5 * time.Second):
		t.Fatal("server SMTP palsu tidak menerima email")
		return kirimanSMTP{}
	}
}

func TestSMTPSenderAmplopAlamatPolosHeaderTetapBernama(t *testing.T) {
	port, hasil := smtpPalsu(t)
	s := &SMTPSender{Host: "127.0.0.1", Port: port, From: "Hana Tours <noreply@hanatours.co.id>"}
	if err := s.Send(context.Background(), Message{To: "budi@example.com", Subject: "Uji", Text: "Halo"}); err != nil {
		t.Fatalf("kirim gagal: %v", err)
	}
	k := tungguKiriman(t, hasil)
	if k.mailFrom != "<noreply@hanatours.co.id>" {
		t.Fatalf("MAIL FROM = %q, mau <noreply@hanatours.co.id>", k.mailFrom)
	}
	if !strings.Contains(k.headerFrom, "Hana Tours") || !strings.Contains(k.headerFrom, "<noreply@hanatours.co.id>") {
		t.Fatalf("header From = %q, nama pengirim harus tetap ada", k.headerFrom)
	}
}

func TestSMTPSenderAlamatPolosTetapJalan(t *testing.T) {
	port, hasil := smtpPalsu(t)
	s := &SMTPSender{Host: "127.0.0.1", Port: port, From: "noreply@hanatours.co.id"}
	if err := s.Send(context.Background(), Message{To: "budi@example.com", Subject: "Uji", Text: "Halo"}); err != nil {
		t.Fatalf("kirim gagal: %v", err)
	}
	if k := tungguKiriman(t, hasil); k.mailFrom != "<noreply@hanatours.co.id>" || !strings.Contains(k.headerFrom, "noreply@hanatours.co.id") {
		t.Fatalf("MAIL FROM/From = %+v", k)
	}
}

// Server palsu menyala, jadi galat hanya bisa datang dari validasi SMTP_FROM, bukan dari koneksi.
func TestSMTPSenderPengirimTidakSahDitolak(t *testing.T) {
	port, _ := smtpPalsu(t)
	s := &SMTPSender{Host: "127.0.0.1", Port: port, From: "Hana Tours"}
	err := s.Send(context.Background(), Message{To: "budi@example.com", Subject: "x", Text: "y"})
	if err == nil || !strings.Contains(err.Error(), "SMTP_FROM tidak sah") {
		t.Fatalf("galat = %v, mau SMTP_FROM tidak sah", err)
	}
}

func TestAlamatPengirim(t *testing.T) {
	for _, c := range []struct{ in, amplop, header string }{
		{"Hana Tours <noreply@hanatours.co.id>", "noreply@hanatours.co.id", `"Hana Tours" <noreply@hanatours.co.id>`},
		{"Hana Tours & Travel <a@b.id>", "a@b.id", `"Hana Tours & Travel" <a@b.id>`},
		{"noreply@hanatours.co.id", "noreply@hanatours.co.id", "<noreply@hanatours.co.id>"},
	} {
		amplop, header, err := alamatPengirim(c.in)
		if err != nil || amplop != c.amplop || header != c.header {
			t.Errorf("alamatPengirim(%q) = %q, %q, %v; mau %q, %q", c.in, amplop, header, err, c.amplop, c.header)
		}
	}
	if _, _, err := alamatPengirim("Hana Tours"); err == nil {
		t.Error("tanpa alamat email harus galat")
	}
}
