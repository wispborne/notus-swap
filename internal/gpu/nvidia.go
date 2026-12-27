package gpu

import (
	"bufio"
	"cmp"
	"context"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// nvidiaFields are the fields asked of nvidia-smi, in this order.
const nvidiaFields = "index,pci.bus_id,name,power.draw,power.limit,temperature.gpu,memory.used,memory.total,utilization.gpu"

const (
	// smiStale is how old a card's reading may be. After this long without
	// one, the card is gone or nvidia-smi is stuck.
	smiStale = 5 * time.Second
	// smiRetry is how long to wait before starting nvidia-smi again after it
	// ends, such as during a driver update. It doubles up to smiRetryMax
	// while nvidia-smi keeps ending without printing anything.
	smiRetry    = 5 * time.Second
	smiRetryMax = time.Minute
)

// smiStream reads the NVIDIA cards from one nvidia-smi that keeps running and
// prints a line per card every second. Starting nvidia-smi for each reading
// instead took about 45 ms of CPU time a second. This takes under 2 ms.
type smiStream struct {
	cancel context.CancelFunc

	mu    sync.Mutex
	cards map[string]smiReading // by card, such as "nvidia0"
}

type smiReading struct {
	Reading
	at time.Time
}

// startSMI starts the program and keeps it running until stop.
func startSMI(program string, args ...string) *smiStream {
	ctx, cancel := context.WithCancel(context.Background())
	s := &smiStream{cancel: cancel, cards: map[string]smiReading{}}
	go func() {
		wait := smiRetry
		for {
			if s.run(ctx, program, args) {
				wait = smiRetry
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, smiRetryMax)
		}
	}()
	return s
}

// run reads one nvidia-smi until it ends or gets stuck. It reports whether
// any card was read.
func (s *smiStream) run(ctx context.Context, program string, args []string) (read bool) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return false
	}
	if err := cmd.Start(); err != nil {
		return false
	}
	defer cmd.Wait()
	endWithUs(cmd.Process)
	// A stuck nvidia-smi is ended, which ends the loop below.
	stuck := time.AfterFunc(2*smiStale, cancel)
	defer stuck.Stop()
	for lines := bufio.NewScanner(out); lines.Scan(); {
		now := time.Now()
		for _, r := range parseNvidia(lines.Text()) {
			stuck.Reset(2 * smiStale)
			s.mu.Lock()
			s.cards[r.Card], read = smiReading{r, now}, true
			s.mu.Unlock()
		}
	}
	cancel()
	return read
}

// latest lists each card's newest reading, in nvidia-smi's order.
func (s *smiStream) latest(now time.Time) []Reading {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Reading
	for _, r := range s.cards {
		if now.Sub(r.at) <= smiStale {
			out = append(out, r.Reading)
		}
	}
	slices.SortFunc(out, func(a, b Reading) int {
		return cmp.Or(cmp.Compare(len(a.Card), len(b.Card)), cmp.Compare(a.Card, b.Card))
	})
	return out
}

func (s *smiStream) stop() { s.cancel() }

// parseNvidia reads nvidia-smi's CSV: one line per card, in the order of
// nvidiaFields. Memory is in MiB. A field the card doesn't report reads
// "[N/A]" or "[Not Supported]".
func parseNvidia(text string) []Reading {
	var out []Reading
	for _, line := range strings.Split(text, "\n") {
		f := strings.Split(line, ",")
		if len(f) != 9 {
			continue
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		r := Reading{Card: "nvidia" + f[0], PCI: nvidiaPCI(f[1]), Name: f[2]}
		r.Watts = parseNum(f[3])
		r.PowerCapW = parseNum(f[4])
		r.TempC = parseNum(f[5])
		r.VRAMUsed = asInt(scaled(parseNum(f[6]), 1<<20))
		r.VRAMTotal = asInt(scaled(parseNum(f[7]), 1<<20))
		r.BusyPercent = parseNum(f[8])
		r.Integrated = r.VRAMTotal != nil && *r.VRAMTotal < integratedBelow
		out = append(out, r)
	}
	return out
}

// nvidiaPCI turns nvidia-smi's "00000000:01:00.0" into "0000:01:00.0", the
// form Linux uses, so a card keeps one name on both.
func nvidiaPCI(s string) string {
	s = strings.ToLower(s)
	if domain, rest, ok := strings.Cut(s, ":"); ok && len(domain) == 8 {
		return domain[4:] + ":" + rest
	}
	return s
}

func parseNum(s string) *float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}
