package lgpdincidents_test

import (
	"context"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"github.com/jeffersongoncalves/laravel-go-lgpd-incidents"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func at(value string) time.Time { return must(time.Parse(time.RFC3339Nano, value)) }

func newApp(t *testing.T) (*laraveltest.Client, context.Context, *lgpdincidents.Package) {
	client := laraveltest.New(t, laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{lgpdincidents.New()},
	}, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:"}), laraveltest.RefreshDatabase)
	ctx := client.Context()
	return client, ctx, lgpdincidents.From(ctx)
}

func TestDeadlineSkipsWeekendsAndHolidays(t *testing.T) {
	// Wednesday; Friday Nov 20 is a national holiday (Consciência Negra).
	due := lgpdincidents.New().Deadline(at("2026-11-18T15:00:00-03:00"))
	if !due.Equal(at("2026-11-24T23:59:59.999999999-03:00")) {
		t.Errorf("due = %v", due)
	}
}

func TestIncidentLifecycleAndOverdueChecks(t *testing.T) {
	client, ctx, incidents := newApp(t)
	subjects := int64(1200)
	discovered := at("2026-01-05T10:00:00Z")
	leak := must(incidents.Open(ctx, "Leaked backup", &discovered, lgpdincidents.Details{
		DataCategories: []string{"email", "password"}, AffectedSubjects: &subjects}))
	if !leak.IsOverdue() || len(must(lgpdincidents.Overdue(ctx))) != 1 {
		t.Fatal("overdue")
	}

	if incidents.Close(ctx, &leak, "") == nil {
		t.Error("assess first")
	}
	if incidents.Complement(ctx, &leak, nil) == nil {
		t.Error("no partial notice")
	}
	ok(t, incidents.Assess(ctx, &leak, lgpdincidents.Relevant, "Rotated credentials"))
	notified := at("2026-01-06T10:00:00Z")
	ok(t, incidents.NotifyAnpd(ctx, &leak, "ANPD-123", &notified, true))
	if !leak.IsComplementOverdue() || len(must(lgpdincidents.ComplementOverdue(ctx))) != 1 {
		t.Error("complement overdue")
	}
	client.Command("lgpd:incidents-overdue").AssertSuccessful().
		AssertOutputContains("1 overdue incident(s).").AssertOutputContains("1 overdue ANPD complement(s).")
	ok(t, incidents.Complement(ctx, &leak, nil))
	if len(must(lgpdincidents.ComplementOverdue(ctx))) != 0 {
		t.Error("complemented")
	}

	if !leak.IsPending() {
		t.Error("subjects not notified yet")
	}
	ok(t, incidents.NotifySubjects(ctx, &leak, nil))
	if len(must(lgpdincidents.Overdue(ctx))) != 0 {
		t.Error("notified")
	}
	ok(t, incidents.Close(ctx, &leak, ""))
	if leak.Measures == nil || *leak.Measures != "Rotated credentials" {
		t.Errorf("measures = %v", leak.Measures)
	}

	minor := must(incidents.Open(ctx, "Misdirected email", nil, lgpdincidents.Details{}))
	ok(t, incidents.Assess(ctx, &minor, lgpdincidents.Low, ""))
	if minor.IsPending() {
		t.Error("low risk needs no notice")
	}

	if incidents.Forget(ctx, &leak) == nil {
		t.Error("kept for 5 years")
	}
	if n := must(model.Query[lgpdincidents.Incident]().Count(ctx)); n != 2 {
		t.Errorf("incidents = %d", n)
	}
}
