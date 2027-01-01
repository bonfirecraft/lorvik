package server

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/bonfirecraft/lorvik/internal/apitypes"
	"github.com/bonfirecraft/lorvik/internal/domain"
	"github.com/bonfirecraft/lorvik/internal/query"
)

type pulseCardStats struct {
	kind           domain.CardKind
	reopens        int
	expiredClaims  int
	waitingBounces int
	comments       int
	firstWorking   *time.Time
	doneAt         *time.Time
	lastCloser     *domain.ActorRef
	activeHours    float64
	waitingHours   float64
	blockedHours   float64
	lastState      domain.Status
	lastStateAt    time.Time
	hasState       bool
}

type pulseBucketSpec struct {
	start   time.Time
	step    time.Duration
	count   int
	labelFn func(time.Time) string
}

func pulseWindowDuration(raw string) (string, time.Duration, error) {
	switch raw {
	case "", "7d":
		return "7d", 7 * 24 * time.Hour, nil
	case "24h":
		return "24h", 24 * time.Hour, nil
	case "30d":
		return "30d", 30 * 24 * time.Hour, nil
	case "90d":
		return "90d", 90 * 24 * time.Hour, nil
	default:
		return "", 0, invalidField("window", "must be one of 24h, 7d, 30d, 90d")
	}
}

func makePulseBuckets(winName string, since, now time.Time) ([]apitypes.PulseDay, pulseBucketSpec) {
	startUTC := since.UTC()
	nowUTC := now.UTC()
	var spec pulseBucketSpec
	switch winName {
	case "24h":
		step := 2 * time.Hour
		spec = pulseBucketSpec{
			start:   startUTC,
			step:    step,
			count:   12,
			labelFn: func(t time.Time) string { return t.Format("15:00") },
		}
	case "30d":
		step := 24 * time.Hour
		spec = pulseBucketSpec{
			start:   startUTC,
			step:    step,
			count:   30,
			labelFn: func(t time.Time) string { return t.Format("01-02") },
		}
	case "90d":
		step := 7 * 24 * time.Hour
		spec = pulseBucketSpec{
			start:   startUTC,
			step:    step,
			count:   13,
			labelFn: func(t time.Time) string { return t.Format("01-02") },
		}
	default: // 7d
		step := 24 * time.Hour
		spec = pulseBucketSpec{
			start:   startUTC,
			step:    step,
			count:   7,
			labelFn: func(t time.Time) string { return t.Format("01-02") },
		}
	}
	days := make([]apitypes.PulseDay, spec.count)
	for i := range spec.count {
		labelAt := spec.start.Add(time.Duration(i+1) * spec.step)
		if labelAt.After(nowUTC) {
			labelAt = nowUTC
		}
		days[i] = apitypes.PulseDay{Date: spec.labelFn(labelAt)}
	}
	return days, spec
}

func pulseBucketIndex(spec pulseBucketSpec, at time.Time) int {
	t := at.UTC()
	if t.Before(spec.start) {
		return -1
	}
	idx := int(t.Sub(spec.start) / spec.step)
	if idx >= spec.count {
		return spec.count - 1
	}
	return idx
}

// GetPulse computes operational flow analytics across the caller's visible
// projects (or one project) over the requested window.
func (s *Service) GetPulse(ctx context.Context, project, window string) (apitypes.Pulse, error) {
	p, err := s.principal(ctx)
	if err != nil {
		return apitypes.Pulse{}, err
	}
	winName, dur, err := pulseWindowDuration(window)
	if err != nil {
		return apitypes.Pulse{}, err
	}
	now := s.now()
	since := now.Add(-dur)
	daily, bucketSpec := makePulseBuckets(winName, since, now)

	var projIDs []domain.ID
	projSlugs := map[domain.ID]string{}
	projNames := map[domain.ID]string{}
	scopeLabel := "all"
	if project == "" || project == "all" {
		visible, _, verr := s.visibleProjects(ctx, s.store, p)
		if verr != nil {
			return apitypes.Pulse{}, verr
		}
		for _, pr := range visible {
			if pr.Status.Alive() {
				projIDs = append(projIDs, pr.ID)
				projSlugs[pr.ID] = pr.Slug
				projNames[pr.ID] = pr.Name
			}
		}
	} else {
		pr, _, perr := s.project(ctx, s.store, p, project)
		if perr != nil {
			return apitypes.Pulse{}, perr
		}
		projIDs = []domain.ID{pr.ID}
		projSlugs[pr.ID] = pr.Slug
		projNames[pr.ID] = pr.Name
		scopeLabel = pr.Slug
	}

	out := apitypes.Pulse{
		Window:            winName,
		Project:           scopeLabel,
		GeneratedAt:       now,
		DailyActivity:     daily,
		StalledClaimCards: []apitypes.StalledClaimCard{},
		Projects:          []apitypes.ProjectPulse{},
		ThrashingCards:    []apitypes.ThrashingCard{},
		ActorScorecard:    []apitypes.ActorPulse{},
		StoryTimelines:    []apitypes.StoryTimeline{},
	}
	if len(projIDs) == 0 {
		return out, nil
	}

	// Load cards across selected projects (bounded pages).
	cards := make([]domain.Card, 0, 200)
	cardByID := map[domain.ID]domain.Card{}
	var cur *query.CardCursor
	for range 5 {
		batch, rem, lerr := s.store.ListCardsIn(ctx, projIDs, query.CardFilter{
			Page:   query.Page{Limit: apitypes.MaxPageSize},
			Cursor: cur,
		})
		if lerr != nil {
			return apitypes.Pulse{}, fmt.Errorf("pulse list cards: %w", lerr)
		}
		for _, c := range batch {
			cards = append(cards, c)
			cardByID[c.ID] = c
		}
		if rem == 0 || len(batch) == 0 {
			break
		}
		last := batch[len(batch)-1]
		cur = &query.CardCursor{ID: last.ID}
	}

	// Load recent events in the window across selected projects, paging backwards
	// from the newest event. ListEventsBefore returns oldest-first within each
	// batch, so batch[0] is the oldest event seen so far.
	evs := make([]domain.Event, 0, 400)
	before := query.EventPosition{ID: math.MaxInt64}
	for range 10 {
		batch, rem, eerr := s.store.ListEvents(ctx, p.OrgID, query.EventFilter{
			ProjectIDs: projIDs,
			Before:     before,
			Limit:      apitypes.MaxPageSize,
			Limited:    p.limitedReach(),
		})
		if eerr != nil {
			return apitypes.Pulse{}, fmt.Errorf("pulse list events: %w", eerr)
		}
		for _, ev := range batch {
			if !ev.CreatedAt().Before(since) {
				evs = append(evs, ev)
			}
		}
		if rem == 0 || len(batch) == 0 || batch[0].CreatedAt().Before(since.Add(-time.Minute)) {
			break
		}
		before = positionOf(batch[0])
	}

	// Load agents for harness labels.
	agentHarness := map[domain.ID]string{}
	agents, aerr := s.store.ListAgents(ctx, p.OrgID, true)
	if aerr != nil {
		return apitypes.Pulse{}, fmt.Errorf("pulse list agents: %w", aerr)
	}
	for _, a := range agents {
		agentHarness[a.ID] = a.Harness.String()
	}

	// Live counts & stalled claims.
	liveClaims, _, cerr := s.store.ListLiveClaims(ctx, p.OrgID, projIDs, now, apitypes.MaxPageSize, nil)
	if cerr != nil {
		return apitypes.Pulse{}, fmt.Errorf("pulse list claims: %w", cerr)
	}
	for _, cl := range liveClaims {
		held := now.Sub(cl.ClaimedAt)
		if held > 2*time.Hour {
			out.StalledClaims++
			out.StalledClaimCards = append(out.StalledClaimCards, apitypes.StalledClaimCard{
				Project: projSlugs[cl.ProjectID],
				Number:  cl.Number,
				Title:   cl.Title,
				Holder:  toActor(cl.Actor),
				Session: cl.Session,
				Hours:   round1(held.Hours()),
			})
		}
	}
	slices.SortFunc(out.StalledClaimCards, func(a, b apitypes.StalledClaimCard) int {
		return cmp.Or(cmp.Compare(b.Hours, a.Hours), cmp.Compare(a.Number, b.Number))
	})
	if len(out.StalledClaimCards) > 10 {
		out.StalledClaimCards = out.StalledClaimCards[:10]
	}

	projRows := make(map[domain.ID]*apitypes.ProjectPulse, len(projIDs))
	for _, pid := range projIDs {
		projRows[pid] = &apitypes.ProjectPulse{Slug: projSlugs[pid], Name: projNames[pid]}
	}
	for _, c := range cards {
		pr := projRows[c.ProjectID]
		if c.Status == domain.StatusReady {
			if c.Kind == domain.KindQuestion {
				out.OpenQuestions++
				if pr != nil {
					pr.AwaitingHuman++
				}
			}
			if c.Kind == domain.KindDecision {
				out.DecisionsOpen++
				if pr != nil {
					pr.AwaitingHuman++
				}
			}
		}
		if c.Status == domain.StatusWorking && c.Kind != domain.KindStory && pr != nil {
			pr.Working++
		}
	}

	// Aggregate events per card and per actor.
	type actorStats struct {
		actor          domain.ActorRef
		completed      int
		questionsAsked int
		expiredClaims  int
		reopened       int
		cycles         []float64
	}
	cStats := map[domain.ID]*pulseCardStats{}
	aStats := map[domain.ActorRef]*actorStats{}
	getC := func(id domain.ID) *pulseCardStats {
		st, ok := cStats[id]
		if !ok {
			kind := domain.KindTask
			if c, exists := cardByID[id]; exists {
				kind = c.Kind
			}
			st = &pulseCardStats{kind: kind}
			cStats[id] = st
		}
		return st
	}
	getA := func(a domain.ActorRef) *actorStats {
		st, ok := aStats[a]
		if !ok {
			st = &actorStats{actor: a}
			aStats[a] = st
		}
		return st
	}

	var (
		totalClaims         int
		totalExpiredClaims  int
		cycleHours          []float64
		waitHours           []float64
		questionAnswerHours []float64
		sumActive, sumWait  float64
		sumBlocked          float64
	)

	// Sort events chronologically so state durations accumulate accurately.
	slices.SortFunc(evs, func(a, b domain.Event) int {
		return cmp.Or(a.CreatedAt().Compare(b.CreatedAt()), cmp.Compare(a.ID, b.ID))
	})

	for _, ev := range evs {
		var pl map[string]any
		if len(ev.Payload) > 0 {
			_ = json.Unmarshal(ev.Payload, &pl)
		}
		str := func(k string) string {
			if pl == nil {
				return ""
			}
			v, _ := pl[k].(string)
			return v
		}
		evAt := ev.CreatedAt()
		bIdx := pulseBucketIndex(bucketSpec, evAt)

		switch ev.Type {
		case domain.EventCardCreated:
			cs := getC(ev.Subject.ID)
			if k, err := domain.ParseCardKind(str("kind")); err == nil {
				cs.kind = k
			}
			cs.lastState = domain.StatusReady
			if st, err := domain.ParseStatus(str("status")); err == nil {
				cs.lastState = st
			}
			cs.lastStateAt = evAt
			cs.hasState = true
			switch str("kind") {
			case "question":
				getA(ev.Actor).questionsAsked++
				out.Summary.HumanAttentionEvents++
				if bIdx >= 0 {
					out.DailyActivity[bIdx].HumanAsks++
				}
			case "decision":
				if str("status") == "ready" {
					out.Summary.HumanAttentionEvents++
					if bIdx >= 0 {
						out.DailyActivity[bIdx].HumanAsks++
					}
				}
			}

		case domain.EventCardClaimed:
			totalClaims++
			cs := getC(ev.Subject.ID)
			if cs.firstWorking == nil {
				t := evAt
				cs.firstWorking = &t
			}
			accumulateStateTime(cs, evAt)
			cs.lastState = domain.StatusWorking
			cs.lastStateAt = evAt
			cs.hasState = true

		case domain.EventCardClaimExpired:
			totalExpiredClaims++
			getC(ev.Subject.ID).expiredClaims++
			getA(ev.Actor).expiredClaims++

		case domain.EventCardComment:
			getC(ev.Subject.ID).comments++

		case domain.EventCardLinked:
			if str("kind") == "fixes" {
				out.Summary.BugsFiled++
			}

		case domain.EventCardAnswered:
			if c, ok := cardByID[ev.Subject.ID]; ok {
				h := evAt.Sub(c.CreatedAt).Hours()
				if h >= 0 {
					questionAnswerHours = append(questionAnswerHours, h)
				}
			}

		case domain.EventCardStatusChanged:
			from, _ := domain.ParseStatus(str("from"))
			to, _ := domain.ParseStatus(str("to"))
			cs := getC(ev.Subject.ID)
			if k, err := domain.ParseCardKind(str("kind")); err == nil {
				cs.kind = k
			}
			accumulateStateTime(cs, evAt)
			if to == domain.StatusWorking && cs.firstWorking == nil {
				t := evAt
				cs.firstWorking = &t
			}
			if to == domain.StatusWaiting {
				cs.waitingBounces++
			}
			if from.Terminal() && to.Open() {
				cs.reopens++
				out.Summary.ReopenCount++
				if cs.lastCloser != nil {
					getA(*cs.lastCloser).reopened++
				}
			}
			if to.Terminal() {
				actor := ev.Actor
				cs.lastCloser = &actor
			}
			if to == domain.StatusDone {
				t := evAt
				cs.doneAt = &t
				out.Summary.CardsCompleted++
				if bIdx >= 0 {
					out.DailyActivity[bIdx].Completed++
				}
				if cs.kind == domain.KindStory {
					out.Summary.StoriesCompleted++
				}
				if ev.ProjectID != nil {
					if pr := projRows[*ev.ProjectID]; pr != nil {
						pr.Completed++
					}
				}
				as := getA(ev.Actor)
				as.completed++
				if c, ok := cardByID[ev.Subject.ID]; ok && c.Kind == domain.KindTask {
					start := c.CreatedAt
					if cs.firstWorking != nil {
						start = *cs.firstWorking
					}
					if ch := evAt.Sub(start).Hours(); ch >= 0 {
						cycleHours = append(cycleHours, ch)
						as.cycles = append(as.cycles, ch)
					}
				}
			}
			cs.lastState = to
			cs.lastStateAt = evAt
			cs.hasState = true
		}
	}

	// Close open intervals up to now and accumulate flow shares across non-story cards.
	for _, cs := range cStats {
		if cs.hasState && cs.lastState.Open() {
			accumulateStateTime(cs, now)
		}
		if cs.kind == domain.KindStory {
			continue
		}
		sumActive += cs.activeHours
		sumWait += cs.waitingHours
		sumBlocked += cs.blockedHours
		if cs.waitingHours > 0 {
			waitHours = append(waitHours, cs.waitingHours)
		}
	}

	// Also count done cards from card rows whose events fell outside the page cap.
	if out.Summary.CardsCompleted == 0 {
		for _, c := range cards {
			if c.Status == domain.StatusDone && c.ClosedAt != nil && !c.ClosedAt.Before(since) {
				out.Summary.CardsCompleted++
				if bIdx := pulseBucketIndex(bucketSpec, *c.ClosedAt); bIdx >= 0 {
					out.DailyActivity[bIdx].Completed++
				}
				if c.Kind == domain.KindStory {
					out.Summary.StoriesCompleted++
				}
				if pr := projRows[c.ProjectID]; pr != nil {
					pr.Completed++
				}
				if c.Kind == domain.KindTask {
					if h := c.ClosedAt.Sub(c.CreatedAt).Hours(); h >= 0 {
						cycleHours = append(cycleHours, h)
					}
				}
			}
		}
	}

	out.Summary.MedianCycleHours = round1(median(cycleHours))
	out.Summary.MedianWaitHours = round1(median(waitHours))
	out.Summary.MedianQuestionHours = round1(median(questionAnswerHours))

	totalFlow := sumActive + sumWait + sumBlocked
	if totalFlow > 0 {
		out.Summary.ActiveSharePct = round1(100 * sumActive / totalFlow)
		out.Summary.WaitingSharePct = round1(100 * sumWait / totalFlow)
		out.Summary.BlockedSharePct = round1(100 * sumBlocked / totalFlow)
	}
	if totalClaims > 0 {
		out.Summary.ClaimExpiryRatePct = round1(100 * float64(totalExpiredClaims) / float64(totalClaims))
	}

	// Thrashing cards: ranked by churn score.
	type thrashItem struct {
		score int
		card  apitypes.ThrashingCard
	}
	var thrash []thrashItem
	for id, cs := range cStats {
		score := 2*cs.reopens + 2*cs.expiredClaims + cs.waitingBounces
		if cs.comments >= 8 {
			score++
		}
		if score < 2 {
			continue
		}
		c, ok := cardByID[id]
		if !ok {
			continue
		}
		if pr := projRows[c.ProjectID]; pr != nil {
			pr.Thrashing++
		}
		var reasons []string
		if cs.reopens > 0 {
			reasons = append(reasons, fmt.Sprintf("%d reopen(s)", cs.reopens))
		}
		if cs.expiredClaims > 0 {
			reasons = append(reasons, fmt.Sprintf("%d expired claim(s)", cs.expiredClaims))
		}
		if cs.waitingBounces > 0 {
			reasons = append(reasons, fmt.Sprintf("%d wait bounce(s)", cs.waitingBounces))
		}
		if cs.comments >= 8 {
			reasons = append(reasons, fmt.Sprintf("%d comments", cs.comments))
		}
		thrash = append(thrash, thrashItem{
			score: score,
			card: apitypes.ThrashingCard{
				Project:        projSlugs[c.ProjectID],
				Number:         c.Number,
				Title:          c.Title,
				Status:         c.Status.String(),
				Reason:         strings.Join(reasons, ", "),
				Reopens:        cs.reopens,
				ExpiredClaims:  cs.expiredClaims,
				WaitingBounces: cs.waitingBounces,
				Comments:       cs.comments,
			},
		})
	}
	slices.SortFunc(thrash, func(a, b thrashItem) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.card.Number, b.card.Number))
	})
	for i := 0; i < len(thrash) && i < 10; i++ {
		out.ThrashingCards = append(out.ThrashingCards, thrash[i].card)
	}

	// Project breakdown rows sorted by attention load descending.
	for _, pid := range projIDs {
		out.Projects = append(out.Projects, *projRows[pid])
	}
	slices.SortFunc(out.Projects, func(a, b apitypes.ProjectPulse) int {
		loadA := a.AwaitingHuman + a.Thrashing + a.Working
		loadB := b.AwaitingHuman + b.Thrashing + b.Working
		return cmp.Or(cmp.Compare(loadB, loadA), cmp.Compare(a.Slug, b.Slug))
	})

	// Actor scorecard.
	for _, as := range aStats {
		if as.completed == 0 && as.questionsAsked == 0 && as.expiredClaims == 0 && as.reopened == 0 {
			continue
		}
		row := apitypes.ActorPulse{
			Actor:            toActor(as.actor),
			Completed:        as.completed,
			QuestionsAsked:   as.questionsAsked,
			ExpiredClaims:    as.expiredClaims,
			Reopened:         as.reopened,
			MedianCycleHours: round1(median(as.cycles)),
		}
		if as.actor.Kind == domain.ActorAgent {
			row.Harness = agentHarness[as.actor.ID]
		}
		out.ActorScorecard = append(out.ActorScorecard, row)
	}
	slices.SortFunc(out.ActorScorecard, func(a, b apitypes.ActorPulse) int {
		return cmp.Or(cmp.Compare(b.Completed, a.Completed), cmp.Compare(a.Actor.ID, b.Actor.ID))
	})

	// Story timelines: up to 12 stories active or updated within the window.
	var stories []domain.Card
	childrenByStory := map[domain.ID][]domain.Card{}
	for _, c := range cards {
		if c.Kind == domain.KindStory && (!c.UpdatedAt.Before(since) || c.Status.Open()) {
			stories = append(stories, c)
		}
		if c.ParentID != nil {
			childrenByStory[*c.ParentID] = append(childrenByStory[*c.ParentID], c)
		}
	}
	slices.SortFunc(stories, func(a, b domain.Card) int {
		return b.UpdatedAt.Compare(a.UpdatedAt)
	})
	if len(stories) > 12 {
		stories = stories[:12]
	}
	for _, st := range stories {
		end := now
		if st.ClosedAt != nil {
			end = *st.ClosedAt
		}
		totalHrs := math.Max(end.Sub(st.CreatedAt).Hours(), 0.1)
		var readyH, workH, waitH, verifyH float64
		hasVerify := false
		verifyState := ""
		doneChildren := 0
		totalChildren := 0
		for _, ch := range childrenByStory[st.ID] {
			if ch.Verify {
				hasVerify = true
				verifyState = ch.Status.String()
				if cs, ok := cStats[ch.ID]; ok {
					verifyH += cs.activeHours + cs.waitingHours
				}
				continue
			}
			totalChildren++
			if ch.Status == domain.StatusDone {
				doneChildren++
			}
			if cs, ok := cStats[ch.ID]; ok {
				readyH += cs.waitingHours
				workH += cs.activeHours
				waitH += cs.blockedHours
			}
		}
		if readyH+workH+waitH+verifyH == 0 {
			switch st.Status {
			case domain.StatusWorking:
				workH = totalHrs
			case domain.StatusWaiting:
				waitH = totalHrs
			case domain.StatusDone:
				workH = totalHrs
			default:
				readyH = totalHrs
			}
		}
		segs := buildTimelineSegments(readyH, workH, waitH, verifyH, st.Status == domain.StatusDone)
		out.StoryTimelines = append(out.StoryTimelines, apitypes.StoryTimeline{
			Project:       projSlugs[st.ProjectID],
			Number:        st.Number,
			Title:         st.Title,
			Status:        st.Status.String(),
			StartedAt:     st.CreatedAt,
			EndedAt:       end,
			TotalHours:    round1(totalHrs),
			DoneChildren:  doneChildren,
			TotalChildren: totalChildren,
			Segments:      segs,
			HasVerify:     hasVerify,
			VerifyState:   verifyState,
		})
	}

	return out, nil
}

func accumulateStateTime(cs *pulseCardStats, until time.Time) {
	if !cs.hasState || !until.After(cs.lastStateAt) {
		return
	}
	hrs := until.Sub(cs.lastStateAt).Hours()
	switch cs.lastState {
	case domain.StatusWorking:
		cs.activeHours += hrs
	case domain.StatusWaiting:
		cs.blockedHours += hrs
	case domain.StatusReady:
		if cs.kind == domain.KindQuestion || cs.kind == domain.KindDecision {
			cs.blockedHours += hrs
		} else {
			cs.waitingHours += hrs
		}
	case domain.StatusBacklog:
		// Parked backlog cards are excluded from flow-time shares.
	}
}

func buildTimelineSegments(readyH, workH, waitH, verifyH float64, done bool) []apitypes.TimelineSegment {
	sum := readyH + workH + waitH + verifyH
	if sum <= 0 {
		sum = 1
	}
	var segs []apitypes.TimelineSegment
	add := func(state string, h float64) {
		if h <= 0 {
			return
		}
		segs = append(segs, apitypes.TimelineSegment{
			State: state,
			Hours: round1(h),
			Pct:   round1(100 * h / sum),
		})
	}
	add("ready", readyH)
	add("working", workH)
	add("waiting", waitH)
	add("verify", verifyH)
	if done && len(segs) == 0 {
		segs = append(segs, apitypes.TimelineSegment{State: "done", Hours: 0.1, Pct: 100})
	}
	return segs
}

func median(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := slices.Clone(vals)
	slices.Sort(cp)
	m := len(cp) / 2
	if len(cp)%2 == 1 {
		return cp[m]
	}
	return (cp[m-1] + cp[m]) / 2
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
