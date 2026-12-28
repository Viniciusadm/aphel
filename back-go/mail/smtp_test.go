package mail

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/mail"
	"strings"
	"testing"
)

func sink(t *testing.T, refusal string) (Server, <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	received := make(chan string, 1)
	go func() {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		defer connection.Close()
		io.WriteString(connection, "220 sink\r\n")
		reader := bufio.NewReader(connection)
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			answer := "250 ok"
			switch verb := strings.ToUpper(strings.Fields(line + " .")[0]); {
			case verb == "RCPT" && refusal != "":
				answer = refusal
			case verb == "QUIT":
				answer = "221 bye"
			case verb == "DATA":
				io.WriteString(connection, "354 go\r\n")
				var content strings.Builder
				for {
					line, err := reader.ReadString('\n')
					if err != nil || line == ".\r\n" {
						break
					}
					content.WriteString(line)
				}
				received <- content.String()
			}
			io.WriteString(connection, answer+"\r\n")
		}
	}()
	address := listener.Addr().(*net.TCPAddr)
	return Server{Host: "127.0.0.1", Port: address.Port, Security: SecurityNone, From: "Aphel <aphel@compare.test>"}, received
}

func TestDelivery(t *testing.T) {
	server, received := sink(t, "")
	err := server.Deliver(context.Background(), Message{To: "ana@compare.test", Subject: "Redefinição de senha", HTML: "<p>Olá</p>", Text: "Olá"})
	if err != nil {
		t.Fatal(err)
	}
	message, err := mail.ReadMessage(strings.NewReader(<-received))
	if err != nil {
		t.Fatal(err)
	}
	if to := message.Header.Get("To"); !strings.Contains(to, "ana@compare.test") {
		t.Errorf("to %q", to)
	}
	if kind := message.Header.Get("Content-Type"); !strings.HasPrefix(kind, "multipart/alternative") {
		t.Errorf("content type %q", kind)
	}
}

func TestRefusedRecipient(t *testing.T) {
	server, _ := sink(t, "550 unknown mailbox")
	err := server.Deliver(context.Background(), Message{To: "ana@compare.test", Subject: "x", HTML: "x", Text: "x"})
	if err == nil || !strings.Contains(err.Error(), "550") {
		t.Errorf("got %v", err)
	}
}
