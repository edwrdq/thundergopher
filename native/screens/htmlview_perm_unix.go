//go:build !windows

package screens

import (
	"io/fs"
	"reflect"
)

// ownedBy says whether fi belongs to user uid. Unknown ownership is "no".
func ownedBy(fi fs.FileInfo, uid int) bool {
	v := reflect.ValueOf(fi.Sys())
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return false
	}
	f := v.Elem().FieldByName("Uid")
	return f.IsValid() && f.CanUint() && f.Uint() == uint64(uid)
}

// privateDir: a directory that is ours and mode 0700.
func privateDir(fi fs.FileInfo, uid int) bool {
	return fi.IsDir() && fi.Mode().Perm() == 0o700 && ownedBy(fi, uid)
}

// ourDir: a directory of ours that nobody else can write to.
func ourDir(fi fs.FileInfo, uid int) bool {
	return fi.IsDir() && fi.Mode().Perm()&0o022 == 0 && ownedBy(fi, uid)
}
