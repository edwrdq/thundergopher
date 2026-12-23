//go:build memdrive

package ui

// MemScrollBy scrolls the list by px pixels, for the measurement driver.
func (l *List) MemScrollBy(px int) { l.list.Position.Offset += px }
