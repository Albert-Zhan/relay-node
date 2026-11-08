package rule

import (
	"fmt"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/audit"
)

func BenchmarkDomainRuleMiss(b *testing.B) {
	for _, n := range []int{0, 10, 100, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			m := New()
			rules := make([]api.DetectRule, n)
			for i := range rules {
				matcher, err := audit.Compile("domain_suffix", fmt.Sprintf("example%d.test", i), "block")
				if err != nil {
					b.Fatal(err)
				}
				rules[i] = api.DetectRule{ID: i + 1, Matcher: matcher, Action: "block"}
			}
			if err := m.UpdateRule("node", rules); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if m.Detect("node", "tcp:unmatched.example.org:443", "node|account|1") {
					b.Fatal("unexpected match")
				}
			}
		})
	}
}
