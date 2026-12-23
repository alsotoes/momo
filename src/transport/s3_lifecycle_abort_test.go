package transport

import (
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/storage"
)

// TestParseLifecycleAbortIncompleteMultipartUpload pins #1639: the rule action
// is parsed, validated and round-tripped through the XML formatter.
func TestParseLifecycleAbortIncompleteMultipartUpload(t *testing.T) {
	body := []byte(`<LifecycleConfiguration>
<Rule><ID>abort</ID><Status>Enabled</Status>
<Filter><Prefix>uploads/</Prefix></Filter>
<AbortIncompleteMultipartUpload><DaysAfterInitiation>3</DaysAfterInitiation></AbortIncompleteMultipartUpload>
</Rule></LifecycleConfiguration>`)

	cfg, err := ParseLifecycleConfiguration(body)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(cfg.Rules) != 1 || cfg.Rules[0].AbortIncompleteDays != 3 || cfg.Rules[0].Prefix != "uploads/" {
		t.Fatalf("unexpected rules: %+v", cfg.Rules)
	}
	if days, ok := cfg.AbortIncompleteDaysFor("uploads/big.bin"); !ok || days != 3 {
		t.Fatalf("AbortIncompleteDaysFor(uploads/big.bin) = %d,%v, want 3,true", days, ok)
	}
	if _, ok := cfg.AbortIncompleteDaysFor("other/key"); ok {
		t.Fatal("non-matching prefix must not match the abort rule")
	}

	out := string(FormatLifecycleConfigurationXML(cfg))
	if !strings.Contains(out, "<AbortIncompleteMultipartUpload><DaysAfterInitiation>3</DaysAfterInitiation></AbortIncompleteMultipartUpload>") {
		t.Fatalf("formatted XML missing abort action: %s", out)
	}

	// A Disabled abort rule is inert.
	cfg.Rules[0].Status = storage.LifecycleDisabled
	if _, ok := cfg.AbortIncompleteDaysFor("uploads/big.bin"); ok {
		t.Fatal("disabled abort rule must not match")
	}
}

func TestParseLifecycleAbortIncompleteMultipartUploadInvalid(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{"zero days", `<LifecycleConfiguration><Rule><ID>a</ID><Status>Enabled</Status><AbortIncompleteMultipartUpload><DaysAfterInitiation>0</DaysAfterInitiation></AbortIncompleteMultipartUpload></Rule></LifecycleConfiguration>`},
		{"negative days", `<LifecycleConfiguration><Rule><ID>a</ID><Status>Enabled</Status><AbortIncompleteMultipartUpload><DaysAfterInitiation>-1</DaysAfterInitiation></AbortIncompleteMultipartUpload></Rule></LifecycleConfiguration>`},
		{"empty abort block", `<LifecycleConfiguration><Rule><ID>a</ID><Status>Enabled</Status><AbortIncompleteMultipartUpload></AbortIncompleteMultipartUpload></Rule></LifecycleConfiguration>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseLifecycleConfiguration([]byte(tc.body))
			if err == nil {
				t.Fatal("expected validation error")
			}
			if !strings.Contains(err.Error(), "AbortIncompleteMultipartUpload") {
				t.Fatalf("error should name the action, got %v", err)
			}
			if !strings.Contains(err.Error(), syscall.EINVAL.Error()) {
				t.Fatalf("error should wrap EINVAL, got %v", err)
			}
		})
	}
}

// TestReaperHonorsLifecycleAbortRuleThreshold pins #1639: a matching enabled
// AbortIncompleteMultipartUpload rule expires an upload earlier than the global
// TTL; a non-matching or absent rule leaves the global TTL in charge.
func TestReaperHonorsLifecycleAbortRuleThreshold(t *testing.T) {
	now := time.Now()
	seedUpload(t, "rule-hit", now.Add(-4*24*time.Hour), "")
	seedUpload(t, "rule-miss", now.Add(-4*24*time.Hour), "")

	SetMultipartLifecycleResolver(func(bucket, key string) (int, bool) {
		if bucket == "b" && key == "uploads/hit" {
			return 3, true
		}
		return 0, false
	})
	t.Cleanup(func() { SetMultipartLifecycleResolver(nil) })

	// Rename the hit session key so the resolver matches only it.
	muUploads.Lock()
	uploads["rule-hit"].key = "uploads/hit"
	uploads["rule-miss"].key = "uploads/miss"
	muUploads.Unlock()

	// Global TTL is 30 days: only the 3-day lifecycle rule can expire rule-hit.
	sessions, _ := ReapExpiredMultipartUploads(30*24*time.Hour, now, t.TempDir())
	if sessions != 1 {
		t.Fatalf("reaped %d sessions, want 1 (rule-hit only)", sessions)
	}
	if hasUpload("rule-hit") {
		t.Fatal("rule-hit should have been reaped by the 3-day lifecycle rule")
	}
	if !hasUpload("rule-miss") {
		t.Fatal("rule-miss is younger than the global TTL and must survive")
	}
}

// TestReaperLifecycleRuleNeverExtendsGlobalTTL ensures the stricter deadline
// wins: a 10-day rule does not keep an upload past the 24h global TTL.
func TestReaperLifecycleRuleNeverExtendsGlobalTTL(t *testing.T) {
	now := time.Now()
	seedUpload(t, "global-wins", now.Add(-48*time.Hour), "")
	SetMultipartLifecycleResolver(func(string, string) (int, bool) { return 10, true })
	t.Cleanup(func() { SetMultipartLifecycleResolver(nil) })

	sessions, _ := ReapExpiredMultipartUploads(24*time.Hour, now, t.TempDir())
	if sessions != 1 || hasUpload("global-wins") {
		t.Fatalf("global TTL must expire the upload despite a longer rule (sessions=%d)", sessions)
	}
}
