package action

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/trustattic/trustattic-cli/internal/cli"
)

func TestParseExpiryDateIsUTC(t *testing.T) {
	got, err := ParseExpiry("2027-01-31")
	require.NoError(t, err)
	require.Equal(t, time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC), got)
}

func TestParseMoment(t *testing.T) {
	for given, want := range map[string][2]time.Time{
		"2026-12-31":           {time.Date(2026, 12, 31, 0, 0, 0, 0, time.Local), time.Date(2027, 1, 1, 0, 0, 0, -1, time.Local)},
		"2026-12-31 14:30":     {time.Date(2026, 12, 31, 14, 30, 0, 0, time.Local), time.Date(2026, 12, 31, 14, 31, 0, -1, time.Local)},
		"2026-12-31T14:30:00Z": {time.Date(2026, 12, 31, 14, 30, 0, 0, time.UTC), time.Date(2026, 12, 31, 14, 30, 0, 0, time.UTC)},
	} {
		for i, end := range []bool{false, true} {
			at, err := ParseMoment(given, end)
			require.NoError(t, err)
			require.True(t, at.Equal(want[i]), "%s, end %v: %s", given, end, at)
		}
	}
	_, err := ParseMoment("soon", false)
	require.ErrorIs(t, err, cli.ErrUsage)
}
