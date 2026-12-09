package load

// dirID is one directory however a path spells it: its device and inode.
type dirID struct {
	dev, ino any
}
