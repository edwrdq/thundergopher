package main

import (
	"fmt"
	"log"
	"os"

	"github.com/edwrdq/thundergopher/mail"
)

func main() {
	acct := mail.Account{
		Host:     "127.0.0.1:1143",
		User:     os.Getenv("TG_IMAP_USER"),
		Pass:     os.Getenv("TG_IMAP_PASS"),
		StartTLS: true,
	}
	msgs, err := mail.Inbox(acct, 25, 14)
	if err != nil {
		log.Fatal(err)
	}
	for _, m := range msgs {
		fmt.Printf("%s  %-30s %s\n", m.Date.Format("Jan 02"), m.From, m.Subject)
	}
	res, err := mail.Search(acct, "voyage", 10)
	if err != nil {
		log.Fatal(err)
	}
	for _, m := range res {
		fmt.Printf("%s  %-30s %s\n", m.Date.Format("Jan 02"), m.From, m.Subject)
	}
}
