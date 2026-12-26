package job

import (
	"testing"
	"time"
)

func TestStaleAnalysisSweepDelayHasJitter(t *testing.T) {
	const (
		interval = 10 * time.Second
		lowest   = 8 * time.Second
		highest  = 12 * time.Second
	)

	shortest, longest := staleAnalysisSweepDelay(interval), staleAnalysisSweepDelay(interval)
	for range 1000 {
		delay := staleAnalysisSweepDelay(interval)
		shortest = min(shortest, delay)
		longest = max(longest, delay)
	}

	if shortest < lowest || longest > highest {
		t.Errorf("delays are between %s and %s, want them within %s and %s", shortest, longest, lowest, highest)
	}
	// With this many delays, some are practically always near both ends.
	if shortest > 9*time.Second || longest < 11*time.Second {
		t.Errorf("delays are between %s and %s, want them to spread by about 20%% in both directions", shortest, longest)
	}
}
