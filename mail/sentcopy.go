package mail

// Helpers for the Sent folder. They only use IMAP (APPEND and SEARCH); they
// never send mail and never touch SMTP.

import (
	"fmt"

	"github.com/emersion/go-imap/v2"
)

// AppendSent stores raw, a complete RFC 5322 message, in the account's Sent
// folder with the \Seen flag. ErrNoFolder when the account has no Sent
// folder. The caller decides whether a copy is needed at all (see
// core.Service.EnsureSentCopy).
func AppendSent(a Account, raw []byte) error {
	f, err := DiscoverFolders(a)
	if err != nil {
		return err
	}
	if f.Sent == "" {
		return fmt.Errorf("%w (no Sent folder)", ErrNoFolder)
	}
	c, closeFn, err := loginClient(a)
	if err != nil {
		return err
	}
	defer closeFn()
	cmd := c.Append(f.Sent, int64(len(raw)), &imap.AppendOptions{Flags: []imap.Flag{imap.FlagSeen}})
	if _, err := cmd.Write(raw); err != nil {
		cmd.Close()
		return fmt.Errorf("append: %w", err)
	}
	if err := cmd.Close(); err != nil {
		return fmt.Errorf("append: %w", err)
	}
	if _, err := cmd.Wait(); err != nil {
		return fmt.Errorf("append: %w", err)
	}
	return nil
}

// HasMessageID reports whether folder holds a message whose Message-ID header
// contains messageID (IMAP SEARCH HEADER). Any failure reports false: the
// caller then appends, and the append fails the same way if the server is
// not reachable. An empty messageID or folder is always false.
func HasMessageID(a Account, folder, messageID string) bool {
	if folder == "" || messageID == "" {
		return false
	}
	c, closeFn, err := loginClient(a)
	if err != nil {
		return false
	}
	defer closeFn()
	if _, err := c.Select(folder, &imap.SelectOptions{ReadOnly: true}).Wait(); err != nil {
		return false
	}
	crit := &imap.SearchCriteria{Header: []imap.SearchCriteriaHeaderField{{Key: "Message-ID", Value: messageID}}}
	found, err := c.UIDSearch(crit, nil).Wait()
	return err == nil && len(found.AllUIDs()) > 0
}
