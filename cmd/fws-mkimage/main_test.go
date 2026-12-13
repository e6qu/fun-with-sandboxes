package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/e6qu/fun-with-sandboxes/internal/image"
)

// command encodes a dylib_command or rpath_command naming s, padded to 8 bytes.
func command(cmd uint32, s string) []byte {
	hdr := 24 // dylib_command: cmd, cmdsize, name offset, timestamp, versions
	if cmd == lcRpath {
		hdr = 12
	}
	size := (hdr + len(s) + 1 + 7) &^ 7
	b := make([]byte, size)
	binary.LittleEndian.PutUint32(b[0:], cmd)
	binary.LittleEndian.PutUint32(b[4:], uint32(size))
	binary.LittleEndian.PutUint32(b[8:], uint32(hdr))
	copy(b[hdr:], s)
	return b
}

func TestMachoRefsSeesEveryDylibCommand(t *testing.T) {
	cmds := [][]byte{
		command(lcLoadDylib, "/usr/lib/libSystem.B.dylib"),
		command(lcLoadWeakDylib, "/nix/store/aaa-weak/lib/libweak.dylib"),
		command(lcReexportDylib, "/nix/store/bbb-re/lib/libre.dylib"),
		command(lcRpath, "/nix/store/ccc-rp/lib"),
	}
	var body bytes.Buffer
	for _, c := range cmds {
		body.Write(c)
	}
	var f bytes.Buffer
	for _, v := range []uint32{0xfeedfacf, 0x0100000c, 0, 2, uint32(len(cmds)), uint32(body.Len()), 0, 0} {
		binary.Write(&f, binary.LittleEndian, v)
	}
	f.Write(body.Bytes())
	p := filepath.Join(t.TempDir(), "bin")
	if err := os.WriteFile(p, f.Bytes(), 0o755); err != nil {
		t.Fatal(err)
	}
	refs, rpaths, _, ok, err := machoRefs(p)
	if err != nil || !ok {
		t.Fatalf("machoRefs: ok=%v err=%v", ok, err)
	}
	for _, want := range []string{"/usr/lib/libSystem.B.dylib", "/nix/store/aaa-weak/lib/libweak.dylib", "/nix/store/bbb-re/lib/libre.dylib"} {
		if !slices.Contains(refs, want) {
			t.Errorf("refs %v miss %s", refs, want)
		}
	}
	if !slices.Equal(rpaths, []string{"/nix/store/ccc-rp/lib"}) {
		t.Errorf("rpaths %v", rpaths)
	}
	if err := verifyRelocated(filepath.Dir(p)); err == nil {
		t.Error("verifyRelocated accepted a file that still loads from /nix/store")
	}
}

func TestMachoRefsIgnoresOtherFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "script")
	os.WriteFile(p, []byte("#!/bin/sh\necho hi\n"), 0o755)
	if _, _, _, ok, err := machoRefs(p); ok || err != nil {
		t.Fatalf("script read as Mach-O: ok=%v err=%v", ok, err)
	}
}

// The archive has a layer per store path and one for the rest, and loads
// into the engine's store as the image the stage holds.
func TestWriteArchiveLayersPerStorePath(t *testing.T) {
	stage := t.TempDir()
	for p, body := range map[string]string{
		"nix/store/aaa-tool/bin/tool": "tool",
		"nix/store/bbb-lib/lib/l":     "lib",
		"entry":                       "entry",
	} {
		os.MkdirAll(filepath.Join(stage, filepath.Dir(p)), 0o755)
		os.WriteFile(filepath.Join(stage, p), []byte(body), 0o755)
	}
	os.MkdirAll(filepath.Join(stage, "bin"), 0o755)
	os.Symlink("../nix/store/aaa-tool/bin/tool", filepath.Join(stage, "bin", "tool"))
	spec := Spec{Tag: "fws/test:1", Config: []byte(`{"Entrypoint":["/entry"],"Healthcheck":{"Test":["CMD","/entry"],"Interval":15000000000,"StartInterval":1000000000}}`)}
	out := filepath.Join(t.TempDir(), "img.tar")
	if err := writeArchive(stage, t.TempDir(), spec, []string{"/nix/store/bbb-lib", "/nix/store/aaa-tool"}, out, runtime.GOARCH, nil); err != nil {
		t.Fatal(err)
	}
	s, err := image.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	loaded, err := s.Load(f)
	if err != nil {
		t.Fatal(err)
	}
	img := loaded[0]
	if img.RepoTags[0] != "fws/test:1" || len(img.LayerSizes) != 3 || len(img.Config.History) != 3 {
		t.Fatalf("loaded %+v", img)
	}
	if img.Config.History[0].CreatedBy != "fws-mkimage: /nix/store/aaa-tool" || img.Config.Config.Entrypoint[0] != "/entry" ||
		img.HealthStartInterval != time.Second {
		t.Fatalf("history %+v, config %+v", img.Config.History, img.Config.Config)
	}
	root := s.Root(img.ID)
	for _, p := range []string{"nix/store/aaa-tool/bin/tool", "nix/store/bbb-lib/lib/l", "entry", "bin/tool"} {
		if _, err := os.Stat(filepath.Join(root, p)); err != nil {
			t.Fatalf("the loaded root lacks %s: %v", p, err)
		}
	}
	v, _, err := s.V1Image("fws/test:1")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := v.Manifest()
	if m.MediaType != "application/vnd.oci.image.manifest.v1+json" || m.Layers[0].MediaType != "application/vnd.oci.image.layer.v1.tar+gzip" {
		t.Fatalf("manifest %+v", m)
	}
}

func TestRewriteShebangs(t *testing.T) {
	stage, overlay := t.TempDir(), t.TempDir()
	store := filepath.Join(stage, storeDir)
	write := func(rel, body string) string {
		p := filepath.Join(store, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	os.MkdirAll(filepath.Join(stage, "bin"), 0o755)
	os.Symlink("../nix/store/aaa-python/bin/python3.14", filepath.Join(stage, "bin", "python3.14"))
	pip := write("aaa-python/bin/pip", "#!/nix/store/aaa-python/bin/python3.14 -s\nimport pip\n")
	wrapper := write("bbb-wrap/bin/tool", "#!/nix/store/ccc-bash-5/bin/bash -e\nexec \"/nix/store/bbb-wrap/bin/.tool-wrapped\" \"$@\"\n")
	perl := write("ddd/bin/script", "#!/nix/store/eee-perl/bin/perl\nprint 1\n")
	plain := write("fff/bin/data", "not a script\n")
	empty := write("fff/share/empty", "")
	short := write("fff/share/short", "#!/nix")
	sh := write("fff/bin/sh-script", "#!/bin/sh\necho /nix/store/x\n")
	bare := write("ggg/bin/bare", "#!/nix/store/ccc-bash-5/bin/bash")
	if err := rewriteShebangs(stage, overlay); err != nil {
		t.Fatal(err)
	}
	// The rewrite through /bin goes to the overlay, leaving the store
	// path as the closure holds it.
	pipOver := filepath.Join(overlay, "nix/store/aaa-python/bin/pip")
	for p, want := range map[string]string{
		pip:     "#!/nix/store/aaa-python/bin/python3.14 -s\nimport pip\n",
		pipOver: "#!/usr/bin/env -S python3.14 -s\nimport pip\n",
		wrapper: "#!/bin/bash -e\nexec \"${SANDBOX_ROOT}/nix/store/bbb-wrap/bin/.tool-wrapped\" \"$@\"\n",
		perl:    "#!/nix/store/eee-perl/bin/perl\nprint 1\n",
		plain:   "not a script\n",
		empty:   "",
		short:   "#!/nix",
		sh:      "#!/bin/sh\necho /nix/store/x\n",
		bare:    "#!/bin/bash\n",
	} {
		if b, _ := os.ReadFile(p); string(b) != want {
			t.Errorf("%s reads %q, want %q", p, b, want)
		}
	}
	if fi, _ := os.Stat(pipOver); fi.Mode().Perm() != 0o755 {
		t.Errorf("pip lost its mode: %v", fi.Mode())
	}
}

// A store path's layer is the same whatever the image puts on /bin, and
// the last layer carries the image's own versions of its files.
func TestStorePathLayersIgnoreBin(t *testing.T) {
	// build makes the image and returns its first layer's diff_id and
	// what its root's pip reads.
	build := func(bins bool) (string, string) {
		stage, overlay := t.TempDir(), t.TempDir()
		p := filepath.Join(stage, "nix/store/aaa-python/bin")
		os.MkdirAll(p, 0o755)
		os.WriteFile(filepath.Join(p, "pip"), []byte("#!/nix/store/aaa-python/bin/python3 -s\nimport pip\n"), 0o755)
		os.WriteFile(filepath.Join(p, "python3"), []byte("py"), 0o755)
		if bins {
			if err := linkBin(stage, "/nix/store/aaa-python"); err != nil {
				t.Fatal(err)
			}
		}
		if err := rewriteShebangs(stage, overlay); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(t.TempDir(), "img.tar")
		spec := Spec{Tag: "fws/py:1", Config: []byte(`{}`)}
		if err := writeArchive(stage, overlay, spec, []string{"/nix/store/aaa-python"}, out, runtime.GOARCH, nil); err != nil {
			t.Fatal(err)
		}
		s, err := image.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(out)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		loaded, err := s.Load(f)
		if err != nil {
			t.Fatal(err)
		}
		img := loaded[0]
		b, _ := os.ReadFile(filepath.Join(s.Root(img.ID), "nix/store/aaa-python/bin/pip"))
		return img.Config.RootFS.DiffIDs[0].String(), string(b)
	}
	plainLayer, plainPip := build(false)
	binLayer, binPip := build(true)
	if plainLayer != binLayer {
		t.Error("the store path's layer differs with the image's /bin")
	}
	if want := "#!/nix/store/aaa-python/bin/python3 -s\nimport pip\n"; plainPip != want {
		t.Errorf("pip reads %q without /bin, want %q", plainPip, want)
	}
	if want := "#!/usr/bin/env -S python3 -s\nimport pip\n"; binPip != want {
		t.Errorf("pip reads %q with /bin, want %q", binPip, want)
	}
}

func TestOutsideHostTrees(t *testing.T) {
	for _, p := range []string{"/usr/lib/node_modules", "/usr/lib", "usr/lib/x", "/System/Library", "/dev/null", "/var/db/x", "/usr/./lib/x"} {
		if outsideHostTrees("file", p) == nil {
			t.Errorf("%s: accepted", p)
		}
	}
	for _, p := range []string{"/usr/local/lib/node_modules", "/usr/libexec/x", "/usr/bin/env", "/library", "/var/dbx"} {
		if err := outsideHostTrees("file", p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

// -own gives a user a directory of the image: its layer names the owner,
// as the store records and the container presents it.
func TestOwnedDirectory(t *testing.T) {
	owners, err := parseOwns([]string{"/home/app=1000:1001"})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"home/app=1:1", "/home/app=x:1", "/home/app", "/home/app=1"} {
		if _, err := parseOwns([]string{bad}); err == nil {
			t.Errorf("-own %q accepted", bad)
		}
	}
	stage := t.TempDir()
	os.MkdirAll(filepath.Join(stage, "home", "app"), 0o755)
	os.MkdirAll(filepath.Join(stage, "etc"), 0o755)
	layer := filepath.Join(t.TempDir(), "layer.tar.gz")
	if err := writeLayer(layer, owners, layerSource{stage, func(string) bool { return true }}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(layer)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]int{}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		got[h.Name] = [2]int{h.Uid, h.Gid}
	}
	if got["home/app/"] != [2]int{1000, 1001} || got["home/"] != [2]int{0, 0} || got["etc/"] != [2]int{0, 0} {
		t.Errorf("owners in the layer: %v", got)
	}
}

// A read-only store file comes to the stage whole and writable, cloned
// where APFS can and copied where it cannot, and replaces what the stage
// held at its path.
func TestCopyFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.WriteFile(src, []byte("#!/bin/sh\necho hi\n"), 0o555); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "stage", "bin", "hi")
	os.MkdirAll(filepath.Dir(dst), 0o755)
	if err := os.Symlink("elsewhere", dst); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o755 {
		t.Errorf("the copy's mode is %v, want -rwxr-xr-x", fi.Mode())
	}
	if b, _ := os.ReadFile(dst); string(b) != "#!/bin/sh\necho hi\n" {
		t.Errorf("the copy reads %q", b)
	}
	// Writing the copy leaves the source as it was.
	if err := os.WriteFile(dst, []byte("changed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(src); string(b) != "#!/bin/sh\necho hi\n" {
		t.Errorf("the source reads %q after the copy was written", b)
	}
}

// A clone is checked against its source byte for byte, across the reads'
// megabyte boundaries and to the end of both.
func TestSameBytes(t *testing.T) {
	dir := t.TempDir()
	data := bytes.Repeat([]byte("fws"), 1<<20)
	src := filepath.Join(dir, "src")
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	zeros := make([]byte, len(data))
	flipped := slices.Clone(data)
	flipped[len(flipped)-1] ^= 1
	for _, c := range []struct {
		name string
		b    []byte
		want bool
	}{
		{"the same", data, true},
		{"zeros of the same size", zeros, false},
		{"its last byte changed", flipped, false},
		{"one byte short", data[:len(data)-1], false},
		{"one byte long", append(slices.Clone(data), 0), false},
		{"empty", nil, false},
	} {
		p := filepath.Join(dir, "clone")
		if err := os.WriteFile(p, c.b, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := sameBytes(in, p); err != nil || got != c.want {
			t.Errorf("%s: sameBytes = %v, %v, want %v", c.name, got, err, c.want)
		}
	}
}
