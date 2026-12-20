package screens

import (
	"math"
	"time"

	"github.com/edwrdq/thundergopher/mail"
)

// Bucket is a day bucket for the mail list's date dividers (dates.ts).
type Bucket string

const (
	BucketToday     Bucket = "today"
	BucketYesterday Bucket = "yesterday"
	BucketWeek      Bucket = "this week"
	BucketOlder     Bucket = "older"
)

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// BucketOf is local-calendar bucketing: today and yesterday by date, "this
// week" for the 5 days before yesterday, "older" before that. Future dates
// (clock skew) count as today.
func BucketOf(date, now time.Time) Bucket {
	now = now.Local()
	date = date.In(now.Location())
	// Round, so a 23- or 25-hour DST day still counts as one day.
	days := int(math.Round(startOfDay(now).Sub(startOfDay(date)).Hours() / 24))
	switch {
	case days <= 0:
		return BucketToday
	case days == 1:
		return BucketYesterday
	case days < 7:
		return BucketWeek
	}
	return BucketOlder
}

// Item is one entry of the list: a divider or a mail row. Index is the row's
// position in the ORIGINAL slice; the cursor counter ("3/50") uses it so
// dividers never shift anything.
type Item struct {
	Divider bool
	Label   Bucket
	Index   int
}

// WithDividers interleaves a divider before each new bucket. Items are
// assumed sorted newest first.
func WithDividers(mails []mail.Summary, now time.Time) []Item {
	out := make([]Item, 0, len(mails)+4)
	var last Bucket
	for i, m := range mails {
		b := BucketOf(m.Date, now)
		if b != last {
			out = append(out, Item{Divider: true, Label: b})
			last = b
		}
		out = append(out, Item{Index: i})
	}
	return out
}

// ShortDate is the date column of a row: the time today, else "Jan 2".
func ShortDate(t, now time.Time) string {
	t = t.In(now.Location())
	if sameDay(t, now) {
		return t.Format("3:04 PM")
	}
	return t.Format("Jan 2")
}

// FullDate is the reader header date.
func FullDate(t time.Time) string {
	return t.Local().Format("Mon, Jan 2, 2006, 3:04 PM")
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}
