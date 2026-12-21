package mail

import (
	"errors"
	"fmt"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// Errors of the message actions. Each is returned before anything on the
// server was changed.
var (
	// ErrUIDValidity: the folder's UIDVALIDITY differs from the one the caller
	// saw (or none was given), so its UIDs may now name other messages.
	ErrUIDValidity = errors.New("the folder changed on the server; refresh and try again")
	// ErrNoSafeExpunge: the server has neither MOVE nor UIDPLUS, so a move
	// could only be done with a plain EXPUNGE that would also remove other
	// messages already flagged \Deleted. It is refused.
	ErrNoSafeExpunge = errors.New("this server cannot move or delete messages safely (no MOVE or UIDPLUS)")
	// ErrNotTrash: permanent deletion is only allowed inside the Trash folder.
	ErrNotTrash = errors.New("permanent delete is only allowed in the Trash folder")
	// ErrInTrash: Delete was asked for a message that is already in Trash; use
	// PermanentDelete (after confirmation).
	ErrInTrash = errors.New("already in Trash; use permanent delete")
	// ErrNoFolder: the account has no Trash / Archive / All Mail folder.
	ErrNoFolder = errors.New("this account has no such folder")
	// ErrSameFolder: source and target folder are the same.
	ErrSameFolder = errors.New("source and target folder are the same")
)

// session is a logged-in connection with one folder selected for writing.
type session struct {
	c *imapclient.Client
}

func (s *session) close() {
	s.c.Logout().Wait()
	s.c.Close()
}

// openFolder connects, logs in, selects folder read-write and checks that its
// UIDVALIDITY equals validity. A zero validity never matches.
func openFolder(a Account, folder string, validity uint32) (*session, error) {
	c, err := dialTimeout(a, callTimeout)
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", a.Host, err)
	}
	if err := c.Login(a.User, a.Pass).Wait(); err != nil {
		c.Close()
		return nil, fmt.Errorf("login: %w", err)
	}
	s := &session{c: c}
	box, err := c.Select(folder, nil).Wait()
	if err != nil {
		s.close()
		return nil, fmt.Errorf("select: %w", err)
	}
	if validity == 0 || box.UIDValidity != validity {
		s.close()
		return nil, ErrUIDValidity
	}
	return s, nil
}

// uidSet builds a set from uids, dropping zeros and duplicates.
func uidSet(uids []uint32) (imap.UIDSet, bool) {
	var set imap.UIDSet
	seen := map[uint32]bool{}
	for _, u := range uids {
		if u == 0 || seen[u] {
			continue
		}
		seen[u] = true
		set.AddNum(imap.UID(u))
	}
	return set, len(seen) > 0
}

func (s *session) caps() (move, uidplus bool) {
	caps := s.c.Caps()
	// IMAP4rev2 includes UIDPLUS. MOVE is only used when advertised by name,
	// because imapclient sends it only then.
	return caps.Has(imap.CapMove), caps.Has(imap.CapUIDPlus) || caps.Has(imap.CapIMAP4rev2)
}

func (s *session) store(set imap.UIDSet, op imap.StoreFlagsOp, flag imap.Flag) error {
	return s.c.Store(set, &imap.StoreFlags{Op: op, Silent: true, Flags: []imap.Flag{flag}}, nil).Close()
}

// SetSeen marks the messages read (seen=true) or unread in folder.
// validity is the UIDVALIDITY the caller saw. An empty uids is a no-op.
func SetSeen(a Account, folder string, validity uint32, uids []uint32, seen bool) error {
	return setFlag(a, folder, validity, uids, imap.FlagSeen, seen)
}

// SetFlagged adds or removes the star (\Flagged).
func SetFlagged(a Account, folder string, validity uint32, uids []uint32, flagged bool) error {
	return setFlag(a, folder, validity, uids, imap.FlagFlagged, flagged)
}

func setFlag(a Account, folder string, validity uint32, uids []uint32, flag imap.Flag, on bool) error {
	set, ok := uidSet(uids)
	if !ok {
		return nil
	}
	s, err := openFolder(a, folder, validity)
	if err != nil {
		return err
	}
	defer s.close()
	op := imap.StoreFlagsDel
	if on {
		op = imap.StoreFlagsAdd
	}
	if err := s.store(set, op, flag); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	return nil
}

// Move moves the messages from one folder to another. It uses IMAP MOVE when
// the server advertises it. Otherwise it copies, flags only those copies'
// sources \Deleted, and removes them with UID EXPUNGE restricted to exactly
// those UIDs, so other messages that are flagged \Deleted survive. Without
// MOVE and UIDPLUS it returns ErrNoSafeExpunge and changes nothing.
func Move(a Account, from, to string, validity uint32, uids []uint32) error {
	if from == to {
		return ErrSameFolder
	}
	set, ok := uidSet(uids)
	if !ok {
		return nil
	}
	s, err := openFolder(a, from, validity)
	if err != nil {
		return err
	}
	defer s.close()
	return s.move(set, to)
}

func (s *session) move(set imap.UIDSet, to string) error {
	hasMove, hasUIDPlus := s.caps()
	if hasMove {
		if _, err := s.c.Move(set, to).Wait(); err != nil {
			return fmt.Errorf("move: %w", err)
		}
		return nil
	}
	if !hasUIDPlus {
		return ErrNoSafeExpunge
	}
	cd, err := s.c.Copy(set, to).Wait()
	if err != nil {
		return fmt.Errorf("copy: %w", err)
	}
	// Remove only what the server says it copied, when it says so.
	del := set
	if cd != nil && len(cd.SourceUIDs) > 0 {
		del = cd.SourceUIDs
	}
	return s.expungeUIDs(del)
}

// expungeUIDs flags the UIDs \Deleted and expunges exactly them. Callers have
// already established that UIDPLUS (or IMAP4rev2) is available.
func (s *session) expungeUIDs(set imap.UIDSet) error {
	if err := s.store(set, imap.StoreFlagsAdd, imap.FlagDeleted); err != nil {
		return fmt.Errorf("store: %w", err)
	}
	if err := s.c.UIDExpunge(set).Close(); err != nil {
		return fmt.Errorf("expunge: %w", err)
	}
	return nil
}

// Archive moves the messages to the account's Archive folder, or, for
// Gmail-style accounts that have only All Mail, to All Mail (which on Gmail
// just removes the INBOX label). ErrNoFolder when neither exists.
func Archive(a Account, from string, validity uint32, uids []uint32) error {
	f, err := DiscoverFolders(a)
	if err != nil {
		return err
	}
	to := f.Archive
	if to == "" {
		to = f.All
	}
	if to == "" {
		return ErrNoFolder
	}
	return Move(a, from, to, validity, uids)
}

// Delete moves the messages to Trash (reversible). If from is already the
// Trash folder it returns ErrInTrash: use PermanentDelete.
func Delete(a Account, from string, validity uint32, uids []uint32) error {
	f, err := DiscoverFolders(a)
	if err != nil {
		return err
	}
	if f.Trash == "" {
		return ErrNoFolder
	}
	if from == f.Trash {
		return ErrInTrash
	}
	return Move(a, from, f.Trash, validity, uids)
}

// PermanentDelete removes the messages for good. It is only allowed when
// folder is the account's Trash folder (ErrNotTrash otherwise, before any
// change). It flags exactly those UIDs \Deleted and UID EXPUNGEs exactly
// them; without UIDPLUS it refuses (ErrNoSafeExpunge) rather than expunge
// everything that happens to be flagged.
func PermanentDelete(a Account, folder string, validity uint32, uids []uint32) error {
	f, err := DiscoverFolders(a)
	if err != nil {
		return err
	}
	if f.Trash == "" || folder != f.Trash {
		return ErrNotTrash
	}
	set, ok := uidSet(uids)
	if !ok {
		return nil
	}
	s, err := openFolder(a, folder, validity)
	if err != nil {
		return err
	}
	defer s.close()
	if _, uidplus := s.caps(); !uidplus {
		return ErrNoSafeExpunge
	}
	return s.expungeUIDs(set)
}
