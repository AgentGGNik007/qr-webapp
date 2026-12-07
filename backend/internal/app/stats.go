package app

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"time"
)

var (
	monthsLong  = []string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}
	monthsShort = []string{"Jan", "Feb", "Mär", "Apr", "Mai", "Jun", "Jul", "Aug", "Sep", "Okt", "Nov", "Dez"}
	dayNames    = []string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}
)

type Period struct {
	Offset  int    `json:"offset"`
	Label   string `json:"label"`
	Month   string `json:"month,omitempty"`
	KWLabel string `json:"kw_label,omitempty"`
	Year    int    `json:"year"`
}

type Stats struct {
	ShlinkAvailable bool     `json:"shlink_available"`
	Total           int      `json:"total"`
	Period          int      `json:"period"`
	Today           int      `json:"today"`
	Labels          []string `json:"labels"`
	Values          []*int   `json:"values"` // null = keine Daten (Zukunft oder vor Erfassungsbeginn)
	FirstDay        string   `json:"first_day"`
	PeriodTitle     string   `json:"period_title"`
	MinWeekOffset   int      `json:"min_week_offset"`
	MinMonthOffset  int      `json:"min_month_offset"`
	Periods         []Period `json:"periods"`
}

// Kalendertage als UTC-Mitternacht, damit Differenzen nicht an der Zeitumstellung kippen.
func day(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func sunday(d time.Time) time.Time { return d.AddDate(0, 0, -int(d.Weekday())) }

func local(d time.Time) time.Time {
	y, m, dd := d.Date()
	return time.Date(y, m, dd, 0, 0, 0, 0, Berlin)
}

const iso = "2006-01-02"

// Statistics baut die Daten für Monats- ("month") oder Wochenansicht ("week").
func (a *App) Statistics(ctx context.Context, mode string, offset int) (Stats, error) {
	today := day(a.Now().In(Berlin))
	var first sql.NullString
	if err := a.Store.DB.QueryRow(`SELECT MIN(date) FROM tracking_days`).Scan(&first); err != nil {
		return Stats{}, err
	}
	firstDay := today
	if d, err := time.Parse(iso, first.String); err == nil && d.Before(today) {
		firstDay = d
	}

	s := Stats{FirstDay: firstDay.Format(iso), ShlinkAvailable: true, Labels: []string{}, Values: []*int{}, Periods: []Period{}}
	s.MinWeekOffset = -int(sunday(today).Sub(sunday(firstDay)).Hours() / 24 / 7)
	s.MinMonthOffset = (firstDay.Year()-today.Year())*12 + int(firstDay.Month()) - int(today.Month())
	offset = max(min(offset, 0), -1200)

	monthStart := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	var start, end time.Time // erster und letzter Tag
	if mode == "week" {
		start = sunday(today).AddDate(0, 0, 7*offset)
		end = start.AddDate(0, 0, 6)
		part := func(d time.Time) string { return fmt.Sprintf("%d. %s", d.Day(), monthsShort[d.Month()-1]) }
		if start.Year() == end.Year() {
			s.PeriodTitle = fmt.Sprintf("%s – %s %d", part(start), part(end), end.Year())
		} else {
			s.PeriodTitle = fmt.Sprintf("%s %d – %s %d", part(start), start.Year(), part(end), end.Year())
		}
		for i := s.MinWeekOffset; i <= 0; i++ {
			// Woche läuft So–Sa: Kalenderwoche des Montags verwenden
			year, kw := sunday(today).AddDate(0, 0, 7*i+1).ISOWeek()
			s.Periods = append(s.Periods, Period{Offset: i, Label: fmt.Sprintf("KW %d %d", kw, year), KWLabel: fmt.Sprintf("KW %d", kw), Year: year})
		}
	} else {
		start = monthStart.AddDate(0, offset, 0)
		end = start.AddDate(0, 1, -1)
		s.PeriodTitle = fmt.Sprintf("%s %d", monthsLong[start.Month()-1], start.Year())
		for i := s.MinMonthOffset; i <= 0; i++ {
			d := monthStart.AddDate(0, i, 0)
			name := monthsLong[d.Month()-1]
			s.Periods = append(s.Periods, Period{Offset: i, Label: fmt.Sprintf("%s %d", name, d.Year()), Month: name, Year: d.Year()})
		}
	}
	slices.Reverse(s.Periods)

	// Besuche je Berliner Kalendertag zählen
	perDay := map[string]int{}
	count := func(from, to time.Time) error {
		visits, err := a.Shlink.Visits(ctx, a.Cfg.ShlinkSlug, local(from), local(to.AddDate(0, 0, 1)).Add(-time.Second))
		for _, v := range visits {
			perDay[v.In(Berlin).Format(iso)]++
		}
		return err
	}
	summary, err := a.Shlink.Get(ctx, a.Cfg.ShlinkSlug)
	if err == nil {
		s.Total = summary.VisitsSummary.NonBots
		err = count(start, end)
	}
	if err == nil && (today.Before(start) || today.After(end)) {
		err = count(today, today)
	}
	if err != nil {
		a.Log.Warn("Statistik: Shlink-Abfrage fehlgeschlagen", "error", err)
		s.ShlinkAvailable = false
	}
	s.Today = perDay[today.Format(iso)]

	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if mode == "week" {
			s.Labels = append(s.Labels, dayNames[d.Weekday()]+" "+d.Format("02.01."))
		} else {
			s.Labels = append(s.Labels, strconv.Itoa(d.Day()))
		}
		var value *int
		n := perDay[d.Format(iso)]
		// Vor Erfassungsbeginn nur dann leer, wenn wirklich nichts gezählt wurde
		if !d.After(today) && (!d.Before(firstDay) || n > 0) {
			value = &n
			s.Period += n
		}
		s.Values = append(s.Values, value)
	}
	return s, nil
}
