package profile

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"html"
	"math"
	"regexp"
	"strings"
	"unicode"
)

//go:embed fonts/ShareTechMono-subset.woff
var fontWOFF []byte

var fontFace = "@font-face{font-family:'STM';src:url(data:font/woff;base64," + base64.StdEncoding.EncodeToString(fontWOFF) + ") format('woff')}"

// charW is Share Tech Mono's advance width as a fraction of the font size.
const charW = 0.54

// chars is how many characters of the given font size fit in width w.
func chars(w, size float64) int { return int(w / (size * charW)) }

type Palette struct {
	Name                       string
	BG, Panel, Border, Grid    string
	Muted, Text, Head, Body    string
	Green, Amber, Cyan, Marker string
	Glow                       float64
}

var (
	Dark = Palette{
		Name: "dark", BG: "#0b0d0a", Panel: "#0e140d", Border: "#2c3a2a", Grid: "#1d2a1c",
		Muted: "#8fa386", Text: "#c8d6c0", Head: "#ffffff", Body: "#a9b8a2",
		Green: "#9cff57", Amber: "#ffb000", Cyan: "#5fd7ff", Marker: "#ffffff", Glow: 0.18,
	}
	Light = Palette{
		Name: "light", BG: "#f5f7f2", Panel: "#ffffff", Border: "#c9d4c3", Grid: "#e3eade",
		Muted: "#566650", Text: "#24301f", Head: "#111a0e", Body: "#3d4a37",
		Green: "#2a7d12", Amber: "#a35700", Cyan: "#0b6a8a", Marker: "#111a0e", Glow: 0.12,
	}
)

const svgStyle = `text{font-family:'STM',ui-monospace,SFMono-Regular,Menlo,monospace}` +
	`.tr{stroke-dasharray:1;stroke-dashoffset:0;animation:draw 1.8s ease-out both}` +
	`.d1{animation-delay:.3s}.d2{animation-delay:.6s}` +
	`.dot{animation:fade .5s 1.8s both}` +
	`@keyframes draw{from{stroke-dashoffset:1}}@keyframes fade{from{opacity:0}}` +
	`@media (prefers-reduced-motion:reduce){.tr,.dot{animation:none}}`

func svgOpen(b *strings.Builder, w, h int, label string, pal Palette, background bool) {
	fmt.Fprintf(b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" role="img" aria-label="%s">`, w, h, w, h, esc(label))
	fmt.Fprintf(b, `<title>%s</title><style>%s%s</style>`, esc(label), fontFace, svgStyle)
	if background {
		fmt.Fprintf(b, `<rect width="%d" height="%d" rx="8" fill="%s"/>`, w, h, pal.BG)
	}
}

func esc(s string) string { return html.EscapeString(s) }

func text(b *strings.Builder, x, y float64, size int, fill, anchor, s string) {
	a := ""
	if anchor != "" {
		a = fmt.Sprintf(` text-anchor="%s"`, anchor)
	}
	fmt.Fprintf(b, `<text x="%.1f" y="%.1f" font-size="%d" fill="%s"%s xml:space="preserve">%s</text>`, x, y, size, fill, a, esc(s))
}

// fit truncates s to n characters, adding an ellipsis when it is cut.
func fit(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n < 1 {
		return ""
	}
	return strings.TrimRight(string(r[:n-1]), " ") + "…"
}

// wrap breaks s into at most maxLines lines of n characters, ending with an ellipsis if anything is left over.
func wrap(s string, n, maxLines int) []string {
	var lines []string
	cur := ""
	words := strings.Fields(s)
	for i, w := range words {
		next := w
		if cur != "" {
			next = cur + " " + w
		}
		if len([]rune(next)) <= n {
			cur = next
			continue
		}
		if cur != "" {
			lines = append(lines, cur)
		}
		cur = w
		if len(lines) == maxLines {
			lines[maxLines-1] = fit(lines[maxLines-1]+" "+strings.Join(words[i:], " "), n)
			return lines
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) > maxLines {
		lines = append(lines[:maxLines-1], fit(strings.Join(lines[maxLines-1:], " "), n))
	}
	for i, l := range lines {
		lines[i] = fit(l, n)
	}
	return lines
}

var (
	reTags      = regexp.MustCompile(`<[^>]*>`)
	reShortcode = regexp.MustCompile(`:[a-z0-9_+\-]+:`)
)

// clean turns a repo description into plain text: no HTML, no emoji or :shortcodes:.
func clean(s string) string {
	s = reTags.ReplaceAllString(s, "")
	s = reShortcode.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.Map(func(r rune) rune {
		if r > 0x2400 || unicode.Is(unicode.So, r) || r == 0xFE0F || r == 0x200D {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

func starPath(cx, cy, r float64) string {
	var pts []string
	for i := 0; i < 10; i++ {
		rr := r
		if i%2 == 1 {
			rr = r * 0.45
		}
		a := -math.Pi/2 + float64(i)*math.Pi/5
		pts = append(pts, fmt.Sprintf("%.1f,%.1f", cx+rr*math.Cos(a), cy+rr*math.Sin(a)))
	}
	return "M" + strings.Join(pts, " L") + "Z"
}

func commas(n int) string {
	s := fmt.Sprintf("%d", n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var out []string
	for len(s) > 3 {
		out = append([]string{s[len(s)-3:]}, out...)
		s = s[:len(s)-3]
	}
	out = append([]string{s}, out...)
	r := strings.Join(out, ",")
	if neg {
		r = "-" + r
	}
	return r
}

func short(n int) string {
	switch {
	case n >= 10000:
		return fmt.Sprintf("%.0fk", float64(n)/1000)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// ----- activity graphic -----

const (
	actW, actH       = 900, 560
	chX, chW, chH    = 32, 586, 150
	cardX, cardW     = 638, 230
	chTop, chGap     = 60, 10
	padT, padB, padX = 34.0, 14.0, 14.0
)

func renderActivity(d *Data, pal Palette, collectingSince string) string {
	var b strings.Builder
	svgOpen(&b, actW, actH, activityAlt(d), pal, true)

	text(&b, chX, 42, 13, pal.Muted, "", fmt.Sprintf("%s · per day · %s – %s",
		d.Login, strings.ToUpper(d.Start.Format("2 Jan")), strings.ToUpper(d.End.Format("2 Jan"))))

	type channel struct {
		label string
		s     Series
		color string
		empty string
	}
	chans := []channel{
		{"CONTRIBUTIONS", d.Contributions, pal.Green, "no data"},
		{"STARS RECEIVED", d.Stars, pal.Amber, "no data"},
		{"NEW FOLLOWERS", d.NewFollowers, pal.Cyan, "collecting data since " + collectingSince},
	}
	for i, c := range chans {
		y := float64(chTop + i*(chH+chGap))
		fmt.Fprintf(&b, `<rect x="%d.5" y="%.1f" width="%d" height="%d" rx="6" fill="%s" stroke="%s"/>`, chX, y+0.5, chW-1, chH-1, pal.Panel, pal.Border)
		for _, gy := range []float64{50, 100} {
			fmt.Fprintf(&b, `<line x1="%d" y1="%.1f" x2="%d" y2="%.1f" stroke="%s"/>`, chX+1, y+gy, chX+chW-1, y+gy, pal.Grid)
		}
		for _, gx := range []float64{0.25, 0.5, 0.75} {
			x := float64(chX) + gx*chW
			fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="%s"/>`, x, y+1, x, y+chH-1, pal.Grid)
		}
		segs, last := tracePoints(c.s, float64(chX), y)
		if len(segs) == 0 {
			text(&b, float64(chX)+chW/2, y+chH/2+14, 13, pal.Muted, "middle", c.empty)
		}
		for _, seg := range segs {
			if len(seg) == 1 {
				continue
			}
			path := "M" + strings.Join(seg, "L")
			fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="%s" stroke-width="6" stroke-opacity="%.2f" stroke-linejoin="round" pathLength="1" class="tr d%d"/>`, path, c.color, pal.Glow, i)
			fmt.Fprintf(&b, `<path d="%s" fill="none" stroke="%s" stroke-width="2" stroke-linejoin="round" pathLength="1" class="tr d%d"/>`, path, c.color, i)
		}
		if last != nil {
			fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="4.5" fill="%s" class="dot"/>`, last[0], last[1], pal.Marker)
		}
		text(&b, float64(chX)+12, y+21, 12, c.color, "", c.label)
		today := "–"
		if v := c.s.Last(); v != nil {
			today = commas(*v)
		}
		fmt.Fprintf(&b, `<text x="%.1f" y="%.1f" font-size="12" fill="%s" text-anchor="end" xml:space="preserve">today <tspan fill="%s" font-size="16">%s</tspan> · %dd %s</text>`,
			float64(chX+chW-12), y+21, pal.Muted, pal.Head, esc(today), Days, esc(commas(c.s.Total())))
	}

	type card struct {
		kind, when, head string
		body             []string
		color            string
	}
	bodyChars := chars(cardW-28, 13)
	headChars := chars(cardW-28, 18)
	var cards []card
	if c := d.LatestCommit; c != nil {
		sha := c.SHA
		if len(sha) > 7 {
			sha = sha[:7]
		}
		cards = append(cards, card{"LAST COMMIT", c.When.Format("2 Jan 15:04"), c.Repo, wrap(sha+" "+c.Message, bodyChars, 4), pal.Green})
	} else {
		cards = append(cards, card{"LAST COMMIT", "", "none yet", nil, pal.Green})
	}
	if s := d.LatestStar; s != nil {
		cards = append(cards, card{"LAST STAR", s.When.Format("2 Jan 15:04"), "@" + s.Login, wrap("starred "+s.Repo, bodyChars, 4), pal.Amber})
	} else {
		cards = append(cards, card{"LAST STAR", "", "none this month", nil, pal.Amber})
	}
	if f := d.LatestFollower; f != nil {
		cards = append(cards, card{"LAST FOLLOWER", "seen " + f.Seen.Format("2 Jan"), "@" + f.Login, []string{"follower #" + commas(f.Number)}, pal.Cyan})
	} else {
		cards = append(cards, card{"LAST FOLLOWER", "", "none yet", nil, pal.Cyan})
	}
	for i, c := range cards {
		y := float64(chTop + i*(chH+chGap))
		fmt.Fprintf(&b, `<rect x="%d.5" y="%.1f" width="%d" height="%d" rx="6" fill="none" stroke="%s"/>`, cardX, y+0.5, cardW-1, chH-1, pal.Border)
		kind := c.kind
		if c.when != "" {
			kind += " · " + c.when
		}
		text(&b, float64(cardX+14), y+24, 12, c.color, "", fit(kind, chars(cardW-28, 12)))
		text(&b, float64(cardX+14), y+50, 18, pal.Head, "", fit(c.head, headChars))
		for j, line := range c.body {
			text(&b, float64(cardX+14), y+74+float64(j)*18, 13, pal.Body, "", line)
		}
	}

	b.WriteString(`</svg>`)
	return b.String()
}

// tracePoints converts a series into polyline segments (split where data is missing) within a channel box.
func tracePoints(s Series, x0, y0 float64) ([][]string, []float64) {
	lo, hi := 0, 0
	any := false
	for _, v := range s {
		if v == nil {
			continue
		}
		if !any || *v > hi {
			hi = *v
		}
		if *v < lo {
			lo = *v
		}
		any = true
	}
	if !any {
		return nil, nil
	}
	if hi == lo {
		hi = lo + 1
	}
	step := (chW - padX*2) / float64(len(s)-1)
	var segs [][]string
	var cur []string
	var last []float64
	for i, v := range s {
		if v == nil {
			if len(cur) > 0 {
				segs = append(segs, cur)
				cur = nil
			}
			continue
		}
		x := x0 + padX + float64(i)*step
		y := y0 + chH - padB - float64(*v-lo)/float64(hi-lo)*(chH-padT-padB)
		cur = append(cur, fmt.Sprintf("%.1f,%.1f", x, y))
		last = []float64{x, y}
	}
	if len(cur) > 0 {
		segs = append(segs, cur)
	}
	return segs, last
}

func activityAlt(d *Data) string {
	parts := []string{fmt.Sprintf("Last %d days: %s contributions, %s stars received", Days, commas(d.Contributions.Total()), commas(d.Stars.Total()))}
	if c := d.LatestCommit; c != nil {
		parts = append(parts, fmt.Sprintf("latest public commit to %s: %s", c.Repo, c.Message))
	}
	if s := d.LatestStar; s != nil {
		parts = append(parts, fmt.Sprintf("latest star from @%s on %s", s.Login, s.Repo))
	}
	if f := d.LatestFollower; f != nil {
		parts = append(parts, fmt.Sprintf("newest follower @%s", f.Login))
	}
	return strings.Join(parts, "; ")
}

// ----- cards -----

const repoW, repoH = 440, 118

// repoGutter is transparent space on a card's inner side, so two cards placed side by side at 50% each
// line up with the full-width images above and below, with a gap between them that matches the line gap
// GitHub leaves under each row of images.
const repoGutter = 4

// renderRepoCard draws a repo card for the left (column 0) or right (column 1) of a two-column grid.
func renderRepoCard(r Repo, login string, pal Palette, column int) string {
	var b strings.Builder
	desc := clean(r.Description)
	label := r.Name
	if desc != "" {
		label += ": " + desc
	}
	svgOpen(&b, repoW+repoGutter, repoH, label, pal, false)
	if column == 1 {
		fmt.Fprintf(&b, `<g transform="translate(%d 0)">`, repoGutter)
	} else {
		b.WriteString(`<g>`)
	}
	fmt.Fprintf(&b, `<rect x=".5" y=".5" width="%d" height="%d" rx="6" fill="%s" stroke="%s"/>`, repoW-1, repoH-1, pal.Panel, pal.Border)

	count := short(r.Stars)
	countX := float64(repoW - 14)
	text(&b, countX, 30, 15, pal.Head, "end", count)
	starX := countX - float64(len(count))*15*charW - 10
	fmt.Fprintf(&b, `<path d="%s" fill="%s"/>`, starPath(starX, 25, 7), pal.Amber)

	nameChars := int((starX - 14 - 20) / (17 * charW))
	text(&b, 14, 30, 17, pal.Green, "", fit(r.Name, nameChars))

	for i, line := range wrap(desc, chars(repoW-28, 13), 2) {
		text(&b, 14, 55+float64(i)*18, 13, pal.Body, "", line)
	}

	var meta []string
	if r.Language != "" {
		meta = append(meta, r.Language)
	}
	if !strings.EqualFold(r.Owner, login) {
		meta = append(meta, r.Owner)
	}
	if r.Archived {
		meta = append(meta, "archived")
	}
	text(&b, 14, 104, 12, pal.Muted, "", strings.Join(meta, " · "))
	if r.RecentStars != nil {
		if *r.RecentStars > 0 {
			text(&b, float64(repoW-14), 104, 12, pal.Amber, "end", fmt.Sprintf("+%d in %dd", *r.RecentStars, Days))
		} else {
			text(&b, float64(repoW-14), 104, 12, pal.Muted, "end", fmt.Sprintf("quiet for %dd", Days))
		}
	}
	b.WriteString(`</g></svg>`)
	return b.String()
}

const postW, postH = 900, 44

type Post struct {
	Title string
	Date  string
	Link  string
	Host  string
}

func renderPostCard(p Post, pal Palette) string {
	var b strings.Builder
	svgOpen(&b, postW, postH, p.Date+" "+p.Title, pal, false)
	fmt.Fprintf(&b, `<rect x=".5" y=".5" width="%d" height="%d" rx="6" fill="%s" stroke="%s"/>`, postW-1, postH-1, pal.Panel, pal.Border)
	text(&b, 14, 28, 13, pal.Amber, "", p.Date)
	titleX := 14 + float64(len(p.Date))*13*charW + 16
	host := p.Host + " ›"
	hostW := float64(len([]rune(host)))*12*charW + 14
	text(&b, titleX, 28, 15, pal.Head, "", fit(p.Title, int((postW-titleX-hostW-16)/(15*charW))))
	text(&b, postW-14, 28, 12, pal.Muted, "end", host)
	b.WriteString(`</svg>`)
	return b.String()
}
