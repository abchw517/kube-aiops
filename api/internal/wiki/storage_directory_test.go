package wiki

import (
	"strings"
	"testing"
)

func TestStorageExport(t *testing.T) {
	b, e := parseDirectory([]byte(`{"format":"storage-v1","results":[{"id":"p1","title":"排查","body":{"storage":{"value":"<p>检查</p><script>secret</script><p>队列 &amp; 延迟</p>"}}}],"_links":{"next":"?cursor=2"}}`))
	if e != nil || len(b.Pages) != 1 || b.Next != "?cursor=2" || b.Pages[0].Body != "检查\n队列 & 延迟" {
		t.Fatal(b, e)
	}
	for _, bad := range []string{`{"results":[]}`, `{"pages":[]}{}`, `{"format":"storage-v1","results":[{"id":"a"}]}`, `{"pages":[]}` + strings.Repeat(" ", 2<<20)} {
		if _, err := parseDirectory([]byte(bad)); err == nil {
			t.Fatal("invalid directory accepted")
		}
	}
}
