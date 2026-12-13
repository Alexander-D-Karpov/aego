package player

import "testing"

func TestProfileRetainsEveryFrameSite(t *testing.T) {
	for _, count := range []int{0, 1, siteTop, siteTop + 6} {
		var report AllocReport
		for i := 0; i < siteTop+1; i++ {
			report.Sites = append(report.Sites, AllocSite{Objects: 100})
		}
		for i := 0; i < count; i++ {
			report.Sites = append(report.Sites, AllocSite{InFrame: true, Objects: 1, Truncated: i%2 == 0})
			report.FrameObjects++
		}
		report.selectSites()
		if len(report.Sites) != max(count, siteTop) {
			t.Fatalf("%d frame sites: got %d total", count, len(report.Sites))
		}
		var total int64
		for _, s := range report.Sites {
			if s.InFrame {
				total += s.Objects
			}
		}
		if total != report.FrameObjects {
			t.Fatalf("frame objects with stack evidence: %d of %d", total, report.FrameObjects)
		}
	}
}
