// Package lgpdincidents is LGPD security incidents (art. 48, Res. CD/ANPD 15/2024) for Laravel
// for Go: register an incident, assess its risk, notify the ANPD and the data subjects within 3
// business days of its discovery (Brazilian holidays skipped), complement a partial ANPD notice
// within 20 business days, list what's overdue (lgpd:incidents-overdue) and keep the records for
// 5 years.
package lgpdincidents

import (
	"context"
	"fmt"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	brazilholidays "github.com/jeffersongoncalves/laravel-go-brazil-holidays"
)

// Risk is the assessment of Res. CD/ANPD 15/2024, art. 5: communicate an incident that may cause
// relevant risk or damage to the data subjects (sensitive data, children, financial or
// authentication data, large scale).
type Risk string

const (
	Low      Risk = "low"
	Relevant Risk = "relevant"
)

// Incident is a security incident record.
type Incident struct {
	ID          int64
	Title       string
	Description *string
	OccurredAt  *time.Time
	// DiscoveredAt is when the controller learned the incident affected personal data: the
	// deadline starts here.
	DiscoveredAt time.Time
	DueAt        time.Time
	// Risk is nil while under assessment.
	Risk               *Risk
	DataCategories     *db.JSON[[]string]
	AffectedSubjects   *int64
	Measures           *string
	AnpdNotifiedAt     *time.Time
	AnpdProtocol       *string
	SubjectsNotifiedAt *time.Time
	ClosedAt           *time.Time
	// ComplementDueAt is set when the ANPD notice was partial (art. 6, § 3).
	ComplementDueAt *time.Time
	ComplementedAt  *time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (Incident) TableName() string { return "lgpd_incidents" }

// IsPending reports an open incident, not assessed as low risk, with the ANPD or the data
// subjects not notified yet.
func (i Incident) IsPending() bool {
	return i.ClosedAt == nil && (i.Risk == nil || *i.Risk != Low) && (i.AnpdNotifiedAt == nil || i.SubjectsNotifiedAt == nil)
}

func (i Incident) IsOverdue() bool      { return i.IsPending() && i.DueAt.Before(time.Now()) }
func (i Incident) OwesComplement() bool { return i.ComplementDueAt != nil && i.ComplementedAt == nil }
func (i Incident) IsComplementOverdue() bool {
	return i.OwesComplement() && i.ComplementDueAt.Before(time.Now())
}

// Details are the optional details of a new incident.
type Details struct {
	Description      string
	OccurredAt       *time.Time
	DataCategories   []string
	AffectedSubjects *int64
}

// Config is from LGPD_INCIDENTS_*.
type Config struct {
	// DeadlineBusinessDays: LGPD_INCIDENTS_DEADLINE_BUSINESS_DAYS, default 3 (art. 6).
	DeadlineBusinessDays int
	// ComplementBusinessDays: LGPD_INCIDENTS_COMPLEMENT_BUSINESS_DAYS, default 20 (art. 6, § 3).
	ComplementBusinessDays int
	// KeepYears: LGPD_INCIDENTS_KEEP_YEARS, default 5 (art. 10): younger records can't be deleted.
	KeepYears int
	// Holidays skipped by the deadlines; defaults to the national ones (pass the registered
	// brazilholidays package for state and city holidays).
	Holidays *brazilholidays.Holidays
}

// DefaultConfig is the Resolution's deadlines.
func DefaultConfig() Config {
	return Config{DeadlineBusinessDays: 3, ComplementBusinessDays: 20, KeepYears: 5, Holidays: brazilholidays.New()}
}

// Package registers the lgpd_incidents migration and lgpd:incidents-overdue.
type Package struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package. configure runs after the env vars.
func New(configure ...func(cfg *Config)) *Package {
	p := &Package{configure: configure, config: DefaultConfig()}
	for _, c := range configure {
		c(&p.config)
	}
	return p
}

// Register reads LGPD_INCIDENTS_*, adds the migration, the command and the service.
func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := DefaultConfig()
	cfg.DeadlineBusinessDays = env.Int("LGPD_INCIDENTS_DEADLINE_BUSINESS_DAYS", cfg.DeadlineBusinessDays)
	cfg.ComplementBusinessDays = env.Int("LGPD_INCIDENTS_COMPLEMENT_BUSINESS_DAYS", cfg.ComplementBusinessDays)
	cfg.KeepYears = env.Int("LGPD_INCIDENTS_KEEP_YEARS", cfg.KeepYears)
	for _, c := range p.configure {
		c(&cfg)
	}
	p.config = cfg
	app.Services(p)
	app.Migrations(Migrations...)
	app.Commands(OverdueCommand{})
	return nil
}

// From resolves the registered service.
func From(ctx context.Context) *Package { return laravel.ServicesOf[*Package](ctx) }

// ponytail: Brasília time, fixed -03:00 (no DST since 2019); other Brazilian zones end the day 1-2h off.
var brasilia = time.FixedZone("BRT", -3*60*60)

// BusinessDeadline is the end of the day days business days after from (Brasília time).
func (p *Package) BusinessDeadline(from time.Time, days int) time.Time {
	d := p.config.Holidays.AddBusinessDays(from.In(brasilia), days)
	return time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, brasilia).Add(-time.Nanosecond)
}

// Deadline is the ANPD deadline of an incident discovered at discoveredAt.
func (p *Package) Deadline(discoveredAt time.Time) time.Time {
	return p.BusinessDeadline(discoveredAt, p.config.DeadlineBusinessDays)
}

// Times are stored in UTC, so the queries compare like with like.
func at(ctx context.Context, t *time.Time) time.Time {
	if t == nil {
		return date.Now(ctx).UTC()
	}
	return t.UTC()
}

// Open registers an incident; discoveredAt nil = now.
func (p *Package) Open(ctx context.Context, title string, discoveredAt *time.Time, details Details) (Incident, error) {
	discovered := at(ctx, discoveredAt)
	i := Incident{Title: title, Description: opt(details.Description), DiscoveredAt: discovered,
		DueAt: p.Deadline(discovered).UTC(), AffectedSubjects: details.AffectedSubjects}
	if details.OccurredAt != nil {
		occurred := details.OccurredAt.UTC()
		i.OccurredAt = &occurred
	}
	if details.DataCategories != nil {
		categories := db.NewJSON(details.DataCategories)
		i.DataCategories = &categories
	}
	err := model.Create(ctx, &i)
	return i, err
}

func measures(i *Incident, given string) *string {
	if given != "" {
		return &given
	}
	return i.Measures
}

// Assess records the risk assessment (and the measures taken, when not empty).
func (p *Package) Assess(ctx context.Context, i *Incident, risk Risk, measuresTaken string) error {
	return model.Update(ctx, i, db.Values{"risk": risk, "measures": measures(i, measuresTaken)})
}

// NotifyAnpd records the ANPD notice (at nil = now). A partial notice must be complemented within
// ComplementBusinessDays.
func (p *Package) NotifyAnpd(ctx context.Context, i *Incident, protocol string, at_ *time.Time, partial bool) error {
	notified := at(ctx, at_)
	var due *time.Time
	if partial {
		d := p.BusinessDeadline(notified, p.config.ComplementBusinessDays).UTC()
		due = &d
	}
	return model.Update(ctx, i, db.Values{"anpd_notified_at": notified, "anpd_protocol": opt(protocol),
		"complement_due_at": due, "complemented_at": nil})
}

// Complement records that the partial ANPD notice was complemented (at nil = now).
func (p *Package) Complement(ctx context.Context, i *Incident, at_ *time.Time) error {
	if i.ComplementDueAt == nil {
		return fmt.Errorf("lgpdincidents: incident [%d] has no partial ANPD notice to complement", i.ID)
	}
	return model.Update(ctx, i, db.Values{"complemented_at": at(ctx, at_)})
}

// NotifySubjects records that the data subjects were notified (at nil = now).
func (p *Package) NotifySubjects(ctx context.Context, i *Incident, at_ *time.Time) error {
	return model.Update(ctx, i, db.Values{"subjects_notified_at": at(ctx, at_)})
}

// Close closes the incident; the risk must be assessed.
func (p *Package) Close(ctx context.Context, i *Incident, measuresTaken string) error {
	if i.Risk == nil {
		return fmt.Errorf("lgpdincidents: assess the risk of incident [%d] before closing it", i.ID)
	}
	return model.Update(ctx, i, db.Values{"closed_at": at(ctx, nil), "measures": measures(i, measuresTaken)})
}

// Forget deletes an incident record, only once it is older than KeepYears.
func (p *Package) Forget(ctx context.Context, i *Incident) error {
	if i.CreatedAt.After(date.Now(ctx).AddDate(-p.config.KeepYears, 0, 0)) {
		return fmt.Errorf("lgpdincidents: incident records must be kept for %d years (Res. CD/ANPD 15/2024, art. 10)", p.config.KeepYears)
	}
	return model.Delete(ctx, i)
}

// Overdue returns the pending incidents past their deadline, oldest first.
func Overdue(ctx context.Context) ([]Incident, error) {
	return model.Query[Incident]().WhereNull("closed_at").
		WhereGroup(func(q *model.Builder[Incident]) *model.Builder[Incident] {
			return q.WhereNull("risk").OrWhere("risk", "<>", Low)
		}).
		WhereGroup(func(q *model.Builder[Incident]) *model.Builder[Incident] {
			return q.WhereNull("anpd_notified_at").OrWhereGroup(func(q *model.Builder[Incident]) *model.Builder[Incident] {
				return q.WhereNull("subjects_notified_at")
			})
		}).
		Where("due_at", "<", at(ctx, nil)).OrderBy("due_at").Get(ctx)
}

// ComplementOverdue returns the partial ANPD notices past their complement deadline.
func ComplementOverdue(ctx context.Context) ([]Incident, error) {
	return model.Query[Incident]().WhereNull("complemented_at").Where("complement_due_at", "<", at(ctx, nil)).
		OrderBy("id").Get(ctx)
}

// OverdueCommand is lgpd:incidents-overdue.
type OverdueCommand struct{}

func (OverdueCommand) Name() string        { return "lgpd:incidents-overdue" }
func (OverdueCommand) Description() string { return "List overdue LGPD incident notices" }
func (OverdueCommand) Run(ctx context.Context, out *console.Console) error {
	incidents, err := Overdue(ctx)
	if err != nil {
		return err
	}
	for _, i := range incidents {
		out.Linef("#%d %s: due %s", i.ID, i.Title, i.DueAt.In(brasilia).Format(time.DateTime))
	}
	out.Linef("%d overdue incident(s).", len(incidents))
	complements, err := ComplementOverdue(ctx)
	if err != nil {
		return err
	}
	for _, i := range complements {
		out.Linef("#%d %s: ANPD complement due %s", i.ID, i.Title, i.ComplementDueAt.In(brasilia).Format(time.DateTime))
	}
	out.Linef("%d overdue ANPD complement(s).", len(complements))
	return nil
}

// Migrations creates lgpd_incidents; Register adds it.
var Migrations = []db.Migration{{Name: "2026_12_07_100000_create_lgpd_incidents_table", Run: func(ctx context.Context) error {
	return schema.Create(ctx, "lgpd_incidents", func(t *schema.Blueprint) {
		t.ID()
		t.String("title")
		t.Text("description").Nullable()
		t.Timestamp("occurred_at").Nullable()
		t.Timestamp("discovered_at")
		t.Timestamp("due_at").Index()
		t.String("risk").Length(20).Nullable()
		t.JSON("data_categories").Nullable()
		t.BigInteger("affected_subjects").Nullable()
		t.Text("measures").Nullable()
		t.Timestamp("anpd_notified_at").Nullable()
		t.String("anpd_protocol").Nullable()
		t.Timestamp("subjects_notified_at").Nullable()
		t.Timestamp("closed_at").Nullable()
		t.Timestamp("complement_due_at").Nullable().Index()
		t.Timestamp("complemented_at").Nullable()
		t.Timestamps()
	})
}}}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
