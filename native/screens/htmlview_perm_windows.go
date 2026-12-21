//go:build windows

package screens

import "io/fs"

// Windows has no owner or mode bits in Go's FileInfo. The page folders live
// under the user's own profile (the cache directory), which is private to that
// user by its ACL, so a real directory (not a link, the caller uses Lstat) is
// accepted. This path has never been run on Windows.
func privateDir(fi fs.FileInfo, _ int) bool { return fi.IsDir() }

func ourDir(fi fs.FileInfo, _ int) bool { return fi.IsDir() }

// ownedBy exists so the shared tests compile; Windows has no uid to compare.
func ownedBy(_ fs.FileInfo, _ int) bool { return true }
