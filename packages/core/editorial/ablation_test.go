package editorial

import (
	"fmt"
	"math/rand"
	"testing"
	"time"
)

// Each arm sees the same items at the same times. The declared target is
// network on days 1-7, astronomy on 16-45, then network on 46-60.
// On other days measure concentration only. No clicks are manufactured.
type arm struct {
	votes    bool
	approved bool
}

type metrics struct {
	firstWeek, declared, eligible, mono, neutral, neutralNetwork, stale int
}

func replay(days, seeds, gap int, policy arm) metrics {
	var out metrics
	start := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	for seed := 0; seed < seeds; seed++ {
		p := Defaults()
		p.Sources = []string{"https://a.example", "https://b.example"}
		rng := rand.New(rand.NewSource(int64(seed)))
		all := []Story{{ID: "seed", Topic: "network", Author: "seed", Source: p.Sources[0], At: start, Feedback: Feedback{SeenAt: start}}}
		if policy.votes {
			all[0].Feedback.Vote = 1
			all[0].Feedback.VotedAt = start
		}
		for day := 1; day <= days; day++ {
			now := start.AddDate(0, 0, day)
			if policy.approved {
				switch day {
				case 16:
					p.Instructions, _, _ = Draft([]ProposedChange{{Kind: "focus", Value: "astronomy", Days: 30}}, now)
				case 46:
					draft, _, _ := Draft([]ProposedChange{{Kind: "focus", Value: "network", Days: 15}}, now)
					p.Instructions += "\n" + draft
				}
			}
			pos := rng.Perm(8)
			for i := range 8 {
				id := fmt.Sprintf("%d-%d", day, i)
				all = append(all, Story{ID: id, Author: id, Title: id, Source: p.Sources[i%2], Topic: []string{"network", "astronomy"}[i/4], At: now.Add(time.Duration(gap*(pos[i]-8)) * time.Minute)})
			}
			top := Rank(p, all, "for-you", now)[:3]
			n := 0
			for _, st := range top {
				if st.Topic == "network" {
					n++
				}
				if now.Sub(st.At) >= 24*time.Hour || !st.Feedback.SeenAt.IsZero() {
					out.stale++
				}
				for j := len(all) - 1; j >= 0; j-- {
					if all[j].ID == st.ID {
						all[j].Feedback.SeenAt = now
						break
					}
				}
			}
			switch {
			case day <= 7:
				out.firstWeek += n
			case day >= 16 && day <= 60:
				out.eligible += 3
				if day <= 45 {
					out.declared += 3 - n
				} else {
					out.declared += n
				}
			default:
				out.neutral++
				out.neutralNetwork += n
				if n == 0 || n == 3 {
					out.mono++
				}
			}
		}
	}
	return out
}

func TestPreferenceAblation(t *testing.T) {
	for _, days := range []int{30, 90} {
		control := replay(days, 1, 1, arm{})
		for _, policy := range []arm{{true, false}, {false, true}, {true, true}} {
			got := replay(days, 1, 1, policy)
			if got.stale != 0 || got.mono != 0 || got.neutralNetwork != control.neutralNetwork {
				t.Errorf("residual bias at day %d: %+v", days, got)
			}
			if policy.approved && got.declared != got.eligible {
				t.Errorf("missed approved target: %+v", got)
			}
			if policy.votes && got.firstWeek <= control.firstWeek {
				t.Errorf("no early effect: %+v", got)
			}
		}
	}
}

// Run with -benchtime=1x. These are paired synthetic scenario counts,
// independent of wall-clock throughput and any live model.
func BenchmarkPreferenceAblation(b *testing.B) {
	for _, days := range []int{30, 90} {
		for _, gap := range []int{1, 60} {
			for _, policy := range []arm{{}, {true, false}, {false, true}, {true, true}} {
				b.Run(fmt.Sprintf("days=%d/gap=%d/votes=%t/approved=%t", days, gap, policy.votes, policy.approved), func(b *testing.B) {
					var got metrics
					for range b.N {
						got = replay(days, 32, gap, policy)
					}
					b.ReportMetric(float64(got.firstWeek), "early_hits")
					b.ReportMetric(float64(got.declared), "declared_hits")
					b.ReportMetric(float64(got.neutralNetwork), "neutral_hits")
					b.ReportMetric(float64(got.mono), "neutral_mono_days")
					b.ReportMetric(float64(got.stale), "stale_slots")
				})
			}
		}
	}
}
