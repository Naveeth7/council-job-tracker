package tracker

import (
	"context"
	"testing"
)

func TestTorbayFeedPreservesDatesAndRestrictsAdvertHost(t *testing.T) {
	s := fixtureScanner(map[string]string{"/jobs.rss": `<rss xmlns:content="http://purl.org/rss/1.0/modules/content/"><channel>
 <item><title>Systems Officer</title><link>https://example.org/jobs/12</link><pubDate>Fri, 04 Dec 2026 11:00:00 +0000</pubDate><content:encoded><![CDATA[<p>Application Deadline: 24 December 2026</p><p>Maintain ICT systems.</p>]]></content:encoded></item>
 <item><title>Other</title><link>https://other.example/jobs/13</link><content:encoded>Different employer</content:encoded></item>
 </channel></rss>`})
	jobs, ch := s.ScanCouncil(context.Background(), Council{Name: "Torbay", URL: "https://example.org/jobs/", Adapter: "torbay", Confirmed: true})
	if ch.Status != "partial" || len(jobs) != 1 || jobs[0].Posted != "2026-12-04" || jobs[0].Deadline != "2026-12-24" || len(jobs[0].Matched) != 1 {
		t.Fatal(ch, jobs)
	}
}
