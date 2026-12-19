// smtptest checks SMTP login for the first configured account. With -send it
// sends ONE test message to the account's own address (never anyone else).
package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"strconv"

	"github.com/edwrdq/thundergopher/config"
	"github.com/edwrdq/thundergopher/mail"
)

func run(send bool) error {
	c, err := config.Load()
	if err != nil {
		return err
	}
	if len(c.Accounts) == 0 {
		return fmt.Errorf("no accounts configured")
	}
	a := c.Accounts[0]
	if a.SMTPHost == "" {
		return fmt.Errorf("account has no smtp host")
	}
	pw, err := config.Password(a.Email)
	if err != nil {
		return fmt.Errorf("password lookup: %w", err)
	}
	acct := mail.Account{
		User:         a.Email,
		Pass:         pw,
		From:         a.Email,
		SMTPHost:     net.JoinHostPort(a.SMTPHost, strconv.Itoa(a.SMTPPort)),
		SMTPStartTLS: a.SMTPStartTLS,
	}
	if send {
		// The recipient is always the account's own address.
		return mail.Send(acct, []string{a.Email}, "thundergopher smtp test", "This is a test message from smtptest.\n")
	}
	return mail.CheckSMTP(acct)
}

func main() {
	send := flag.Bool("send", false, "send one test message to the account's own address")
	flag.Parse()
	if err := run(*send); err != nil {
		fmt.Println("failed:", err)
		os.Exit(1)
	}
	fmt.Println("ok")
}
