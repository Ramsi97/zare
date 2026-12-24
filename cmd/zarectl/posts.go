package main

import (
	"context"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Ramsi97/zare/internal/classify"
	"github.com/Ramsi97/zare/internal/config"
	"github.com/Ramsi97/zare/internal/telegram"
)

// classifyCmd runs the classifier on one text, without touching the database.
func classifyCmd(ctx context.Context, cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("classify", flag.ContinueOnError)
	rules := fs.Bool("rules", false, "use the rules classifier even if GROQ_API_KEY is set")
	file := fs.String("file", "", "read the post text from a file instead of the argument")
	day := fs.String("date", "", "post date YYYY-MM-DD (default today)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	text := strings.Join(fs.Args(), " ")
	if *file != "" {
		b, err := os.ReadFile(*file)
		if err != nil {
			return err
		}
		text = string(b)
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf(`usage: zarectl classify [-rules] [-date YYYY-MM-DD] "post text" | -file post.txt`)
	}
	posted := time.Now()
	if *day != "" {
		var err error
		if posted, err = time.Parse("2006-01-02", *day); err != nil {
			return err
		}
	}
	var c classify.Classifier = classify.Rules{}
	if !*rules {
		c = classify.New(cfg.GroqAPIKey, cfg.GroqModel, 0)
	}
	r, err := c.Classify(ctx, classify.Input{Text: text, PostedAt: posted})
	if err != nil {
		return err
	}
	fmt.Printf("type:         %s\ntitle:        %s\norganization: %s\nlocation:     %s\ndeadline:     %s\nconfidence:   %.2f\nclassifier:   %s\n",
		r.Type, r.Title, r.Organization, r.Location, deadlineText(r.Deadline), r.Confidence, r.Classifier)
	return nil
}

func deadlineText(d *time.Time) string {
	if d == nil {
		return "No deadline given"
	}
	return d.Format("2006-01-02")
}

func posts(ctx context.Context, cfg config.Config, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	fs := flag.NewFlagSet("posts "+args[0], flag.ContinueOnError)
	n := fs.Int("n", 100, "number of posts to export")
	out := fs.String("o", "review.csv", "output CSV file")
	file := fs.String("file", "review.csv", "hand-checked CSV file")
	all := fs.Bool("all", false, "reprocess every post, not only failed or fallback ones")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}

	if args[0] == "eval" { // works offline on the CSV
		f, err := os.Open(*file)
		if err != nil {
			return err
		}
		defer f.Close()
		rep, err := evaluate(f)
		if err != nil {
			return err
		}
		rep.print(os.Stdout)
		return nil
	}

	s, closeFn, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeFn()

	switch args[0] {
	case "stats":
		st, err := s.Stats(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("posts: %d  pending: %d (failing: %d)  duplicates: %d\n", st.Posts, st.Pending, st.Failing, st.Duplicates)
		fmt.Println("by type:      ", sortedMap(st.ByType))
		fmt.Println("by classifier:", sortedMap(st.ByClassifier))
		return nil
	case "reprocess":
		count, err := s.Reprocess(ctx, *all)
		if err != nil {
			return err
		}
		fmt.Printf("%d post(s) queued for processing\n", count)
		return nil
	case "export":
		rows, err := s.ReviewSample(ctx, *n)
		if err != nil {
			return err
		}
		f, err := os.Create(*out)
		if err != nil {
			return err
		}
		defer f.Close()
		w := csv.NewWriter(f)
		w.Write(reviewHeader) //nolint:errcheck // checked by w.Error below
		for _, r := range rows {
			dup := ""
			if r.DuplicateOf != nil {
				dup = strconv.FormatInt(*r.DuplicateOf, 10)
			}
			dl := ""
			if r.Deadline != nil {
				dl = r.Deadline.Format("2006-01-02")
			}
			w.Write([]string{ //nolint:errcheck
				strconv.FormatInt(r.PostID, 10), telegram.PostLink(r.ChannelID, r.Username, r.MessageID), r.Text, dup,
				r.Type, r.Title, r.Organization, r.Location, dl, fmt.Sprintf("%.2f", r.Confidence), r.Classifier,
				"", "", "",
			})
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return err
		}
		fmt.Printf("wrote %d post(s) to %s\nFill in correct_type, and correct_deadline (YYYY-MM-DD or \"none\"), then run: zarectl posts eval -file %s\n", len(rows), *out, *out)
		return nil
	}
	return fmt.Errorf("%s", usage)
}

func sortedMap(m map[string]int64) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%d", k, m[k])
	}
	return strings.Join(parts, " ")
}

var reviewHeader = []string{
	"post_id", "link", "text", "duplicate_of",
	"type", "title", "organization", "location", "deadline", "confidence", "classifier",
	"correct_type", "correct_deadline", "notes",
}

// evalReport scores hand-checked rows. The Stage 3 target is 90% of
// checked posts fully correct (type, and deadline where it was checked).
type evalReport struct {
	Checked, TypeOK, DeadlineChecked, DeadlineOK, AllOK int
	Confusion                                           map[string]int // "predicted -> correct" for type mistakes
}

func evaluate(r io.Reader) (evalReport, error) {
	rep := evalReport{Confusion: map[string]int{}}
	cr := csv.NewReader(r)
	header, err := cr.Read()
	if err != nil {
		return rep, fmt.Errorf("read header: %w", err)
	}
	col := map[string]int{}
	for i, h := range header {
		col[h] = i
	}
	for _, need := range []string{"type", "deadline", "correct_type", "correct_deadline"} {
		if _, ok := col[need]; !ok {
			return rep, fmt.Errorf("missing column %q", need)
		}
	}
	for line := 2; ; line++ {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return rep, fmt.Errorf("line %d: %w", line, err)
		}
		get := func(name string) string { return strings.ToLower(strings.TrimSpace(rec[col[name]])) }
		want := get("correct_type")
		if want == "" {
			continue // not checked yet
		}
		rep.Checked++
		ok := get("type") == want
		if ok {
			rep.TypeOK++
		} else {
			rep.Confusion[get("type")+" -> "+want]++
		}
		if wantDL := get("correct_deadline"); wantDL != "" {
			rep.DeadlineChecked++
			got := get("deadline")
			if wantDL == "none" {
				wantDL = ""
			}
			if got == wantDL {
				rep.DeadlineOK++
			} else {
				ok = false
			}
		}
		if ok {
			rep.AllOK++
		}
	}
	return rep, nil
}

func pct(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

func (r evalReport) print(w io.Writer) {
	fmt.Fprintf(w, "checked posts:    %d\n", r.Checked)
	fmt.Fprintf(w, "type correct:     %d (%.1f%%)\n", r.TypeOK, pct(r.TypeOK, r.Checked))
	fmt.Fprintf(w, "deadline correct: %d of %d checked (%.1f%%)\n", r.DeadlineOK, r.DeadlineChecked, pct(r.DeadlineOK, r.DeadlineChecked))
	all := pct(r.AllOK, r.Checked)
	verdict := "below"
	if all >= 90 {
		verdict = "meets"
	}
	fmt.Fprintf(w, "fully correct:    %d (%.1f%%), %s the 90%% target\n", r.AllOK, all, verdict)
	if len(r.Confusion) > 0 {
		fmt.Fprintln(w, "type mistakes (predicted -> correct):")
		keys := make([]string, 0, len(r.Confusion))
		for k := range r.Confusion {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return r.Confusion[keys[i]] > r.Confusion[keys[j]] })
		for _, k := range keys {
			fmt.Fprintf(w, "  %-28s %d\n", k, r.Confusion[k])
		}
	}
}
