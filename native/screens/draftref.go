package screens

// draftRef names a draft stored in an account's Drafts folder by the UID this
// client got when it appended it. It is only a pointer: nothing here sends.
type draftRef struct {
	account  string
	folder   string
	uid      uint32
	validity uint32
}
