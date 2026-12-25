package mask

import (
	"fmt"
	"iter"
	"math/rand/v2"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// textRecording is a recording of testdata/text with the secrets its
// plan holds, masked once.
type textRecording struct {
	name        string
	long, short []string
	once        sync.Once
	m           *Mask
	raw         []byte
	doc         *Plan
	text        []byte
}

var textRecordings = []*textRecording{
	{name: "matrix", long: matrixLong, short: matrixShort},
	{name: "matrix-create", long: matrixLong, short: matrixShort},
	{name: "secrets", long: []string{textSensitive, "c2stY2FuYXJ5LXNlbnNpdGl2ZS12YXItNGY4MWMy", textPEM, textEnv}, short: []string{textPin}},
	{name: "refused-import-multi", long: matrixLong[1:2]},
	{name: "plain"},
}

func (r *textRecording) load(t testing.TB) {
	r.once.Do(func() {
		r.raw = readFile(t, filepath.Join("testdata", "text", r.name+".json"))
		r.text = readFile(t, filepath.Join("testdata", "text", r.name+".txt"))
		r.m = New([]string{textEnv})
		doc, err := r.m.Plan(r.raw)
		if err != nil {
			t.Fatal(err)
		}
		r.doc = doc
	})
	if r.doc == nil {
		t.Fatal("the recording did not load")
	}
}

// holds fails t when PlanText lets out a text of the recording's plan
// that shows one of its secrets, whatever the text is: a text the pass
// cannot read must be refused, not let out as it is. It reports whether
// PlanText refused the text.
func (r *textRecording) holds(t testing.TB, text []byte) (refused bool) {
	t.Helper()
	got, err := r.m.PlanText(r.raw, r.doc, text)
	if err != nil {
		if got != "" {
			t.Fatalf("PlanText returned a text with the error %v", err)
		}
		return true
	}
	if f := shows(got, r.long, r.short); f != "" {
		t.Fatalf("PlanText let out a text that holds %q:\n%s", f, got)
	}
	for i, line := range strings.Split(got, "\n") {
		if line != escapeControls(line) {
			t.Fatalf("line %d of the text holds a character a terminal acts on: %q", i+1, line)
		}
	}
	return false
}

// FuzzPlanText gives PlanText a text that OpenTofu did not write for the
// plan of a recording. It may refuse the text. It may not panic, and it
// may not return a text that shows a secret of the plan.
//
// The seeds are whole recordings, and Go's fuzzer spends up to a minute
// making each new input smaller, when it reports no executions. Run it
// with -fuzzminimizetime 0:
// `internal/archtest/loopback.sh go test -run '^$' -fuzz '^FuzzPlanText$' -fuzzminimizetime 0 -fuzztime 1m ./internal/mask`.
func FuzzPlanText(f *testing.F) {
	for i, r := range textRecordings {
		r.load(f)
		f.Add(uint8(i), r.text)
	}
	f.Fuzz(func(t *testing.T, which uint8, text []byte) {
		r := textRecordings[int(which)%len(textRecordings)]
		r.load(t)
		r.holds(t, text)
	})
}

// TestPlanTextMutations is the fuzz target's check on texts it makes
// itself, the same ones on every run: each recording's text with parts
// cut, copied, moved, and overwritten, and with the pieces that change
// how the pass reads a line, among them the plan's own secrets in each
// form OpenTofu prints. The texts of a recording are shared out over
// shards that run at once, each with a Mask of its own.
func TestPlanTextMutations(t *testing.T) {
	const rounds, shards = 250, 4
	for _, rec := range textRecordings {
		for shard := range shards {
			t.Run(fmt.Sprintf("%s/%d", rec.name, shard), func(t *testing.T) {
				t.Parallel()
				r := &textRecording{name: rec.name, long: rec.long, short: rec.short}
				r.load(t)
				texts, refused := 0, 0
				for i, text := range mutations(r, rounds) {
					if i%shards != shard {
						continue
					}
					texts++
					if r.holds(t, text) {
						refused++
					}
				}
				t.Logf("%d of %d texts refused", refused, texts)
			})
		}
	}
}

// mutations are count texts made of the recording's, the same on every
// call.
func mutations(r *textRecording, count int) iter.Seq2[int, []byte] {
	tokens := []string{`"`, "\n", "<<-EOT", "EOT", "{", "}", "[", "]", " = ", "  # ", "-> ", "+ ", "- ", "~ ", "jsonencode(", ")", " # forces replacement", "\x1b[2J", "\xff"}
	for _, s := range append(append([]string{}, r.long...), r.short...) {
		q := strconv.Quote(s)
		tokens = append(tokens, s, q, q[1:len(q)-1], "= "+q, `(imported from "`+s+`")`)
		tokens = append(tokens, strings.Split(s, "\n")...)
	}
	return func(yield func(int, []byte) bool) {
		rng := rand.New(rand.NewPCG(1, uint64(len(r.text))))
		for i := range count {
			text := append([]byte{}, r.text...)
			for range 1 + rng.IntN(4) {
				at := rng.IntN(len(text) + 1)
				n := min(rng.IntN(120), len(text)-at)
				switch rng.IntN(5) {
				case 0: // cut
					text = append(text[:at], text[at+n:]...)
				case 1: // copy to another place
					to := rng.IntN(len(text) + 1)
					part := append([]byte{}, text[at:at+n]...)
					text = append(text[:to], append(part, text[to:]...)...)
				case 2: // overwrite with a token
					tok := tokens[rng.IntN(len(tokens))]
					text = append(text[:at], append([]byte(tok), text[at+n:]...)...)
				default: // put a token in
					tok := tokens[rng.IntN(len(tokens))]
					text = append(text[:at], append([]byte(tok), text[at:]...)...)
				}
			}
			if !yield(i, text) {
				return
			}
		}
	}
}
