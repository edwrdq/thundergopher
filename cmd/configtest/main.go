package main

import (
	"fmt"
	"log"
	"os"

	"github.com/edwrdq/thundergopher/config"
)

func main() {
	c, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	if len(c.Accounts) == 0 {
		fmt.Println("no accounts yet, adding Proton")
		c.Accounts = append(c.Accounts, config.Account{
			Name:         "Proton",
			Email:        os.Getenv("TG_IMAP_USER"),
			IMAPHost:     "127.0.0.1",
			IMAPPort:     1143,
			IMAPStartTLS: true,
			SMTPHost:     "127.0.0.1",
			SMTPPort:     1025,
			SMTPStartTLS: true,
		})
		c.Theme = "default"
		if err := c.Save(); err != nil {
			log.Fatal(err)
		}
	}

	email := c.Accounts[0].Email

	ok, err := config.HasPassword(email)
	if err != nil {
		log.Fatal(err)
	}
	if !ok {
		pw := os.Getenv("TG_IMAP_PASS")
		if pw == "" {
			log.Fatal("no password in the keyring and TG_IMAP_PASS is empty")
		}
		if err := config.SetPassword(email, pw); err != nil {
			log.Fatal(err)
		}
		fmt.Println("stored password in the keyring")
	}

	pw, err := config.Password(email)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("password for %s: %d bytes\n", email, len(pw))

	path, _ := config.Path()
	fmt.Println("config at", path)
	for _, a := range c.Accounts {
		fmt.Printf("%s <%s>  imap %s:%d  smtp %s:%d\n",
			a.Name, a.Email, a.IMAPHost, a.IMAPPort, a.SMTPHost, a.SMTPPort)
	}
}
