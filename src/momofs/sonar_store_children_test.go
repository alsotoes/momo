package momofs

import (
	"bytes"
	"testing"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
)

func TestStoreChildrenHelperEdges(t *testing.T) {
	if got := childPrefix(""); got != "" {
		t.Fatalf("empty path prefix: got %q", got)
	}
	if got := childPrefix("/a"); got != "a/" {
		t.Fatalf("root path prefix: got %q", got)
	}

	cases := []struct {
		rp, prefix string
		wantSeg    string
		wantSub    bool
		wantOK     bool
	}{
		{"", "p/", "", false, false},
		{"other/x", "p/", "", false, false},
		{"p/", "p/", "", false, false},
		{"p//x", "p/", "", false, false},
		{"p/a", "p/", "a", false, true},
		{"p/a/b", "p/", "a", true, true},
		{"a/b", "", "a", true, true},
	}
	for _, tc := range cases {
		seg, isSub, ok := childSegment(tc.rp, tc.prefix)
		if seg != tc.wantSeg || isSub != tc.wantSub || ok != tc.wantOK {
			t.Errorf("childSegment(%q,%q) = (%q,%v,%v), want (%q,%v,%v)", tc.rp, tc.prefix, seg, isSub, ok, tc.wantSeg, tc.wantSub, tc.wantOK)
		}
	}

	children := map[string]*Entry{}
	addChildEntry(children, "f", common.FileMetadata{Name: "obj", Size: 1}, false)
	if children["f"].Type != EntryFile || children["f"].Size != 1 {
		t.Fatalf("file entry not added: %+v", children["f"])
	}
	addChildEntry(children, "d", common.FileMetadata{}, true)
	if children["d"].Type != EntryDir {
		t.Fatalf("dir entry not added: %+v", children["d"])
	}
	// Direct file wins over synthetic dir.
	addChildEntry(children, "f", common.FileMetadata{Name: "ignored"}, true)
	if children["f"].Name != "f" || children["f"].Size != 1 {
		t.Fatalf("direct file was overwritten: %+v", children["f"])
	}
	// Synthetic dir remains when another subpath appears.
	before := children["d"]
	addChildEntry(children, "d", common.FileMetadata{}, true)
	if children["d"] != before {
		t.Fatalf("synthetic dir was replaced")
	}
	// Existing dir is replaced by a direct file.
	addChildEntry(children, "d", common.FileMetadata{Name: "file", Size: 2}, false)
	if children["d"].Type != EntryFile || children["d"].Size != 2 {
		t.Fatalf("direct file did not replace dir: %+v", children["d"])
	}
}

func TestStoreChildrenSkipsEntriesWithoutRemotePath(t *testing.T) {
	store, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.Put("obj", "hashobj", 1, "", bytes.NewReader([]byte("x"))); err != nil {
		t.Fatalf("store.Put: %v", err)
	}
	fs := New(store)
	if children := fs.storeChildren(""); len(children) != 0 {
		t.Fatalf("expected no children for empty remote path, got %d", len(children))
	}
}
