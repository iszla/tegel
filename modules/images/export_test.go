package images

// Hold takes one of im's processing slots until release is called.
func Hold(im *Images) (release func()) {
	im.slots <- struct{}{}
	return func() { <-im.slots }
}
