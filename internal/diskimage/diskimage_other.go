//go:build !darwin

package diskimage

func Create(img, volname string, size int64) error { return ErrUnsupported }

func Attach(img, dir string) error { return ErrUnsupported }

func Detach(dir string) error { return ErrUnsupported }

func Fresh(img, dir, volname string, size int64) error { return ErrUnsupported }

func FreshSized(img, dir, volname string, size int64) error { return ErrUnsupported }
