![Laravel Go LGPD Incidents](banners/laravel-go-lgpd-incidents.png)

# Laravel Go LGPD Incidents

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-lgpd-incidents?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-lgpd-incidents/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-lgpd-incidents/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-lgpd-incidents/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-lgpd-incidents?style=flat-square)](LICENSE.md)

LGPD security incidents (art. 48, Res. CD/ANPD 15/2024) for [Laravel for Go](https://go.laravel.com): register an incident, assess its risk, notify the ANPD and the data subjects within 3 business days of its discovery (Brazilian holidays skipped, via [laravel-go-brazil-holidays](https://github.com/jeffersongoncalves/laravel-go-brazil-holidays)), complement a partial ANPD notice within 20 business days, list what's overdue (`lgpd:incidents-overdue`) and keep the records for 5 years.

Go port of [jeffersongoncalves/laravel-lgpd-incidents](https://github.com/jeffersongoncalves/laravel-lgpd-incidents).

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-lgpd-incidents
```

```go
import "github.com/jeffersongoncalves/laravel-go-lgpd-incidents"

laravel.Options{
	Packages: []laravel.Package{lgpdincidents.New()}, // lgpd_incidents migration + lgpd:incidents-overdue
}
```

| Env | Default | |
|---|---|---|
| `LGPD_INCIDENTS_DEADLINE_BUSINESS_DAYS` | `3` | ANPD and data subject notice (art. 6) |
| `LGPD_INCIDENTS_COMPLEMENT_BUSINESS_DAYS` | `20` | Complement of a partial ANPD notice (art. 6, § 3) |
| `LGPD_INCIDENTS_KEEP_YEARS` | `5` | Records younger than this can't be deleted (art. 10) |

Deadlines end at 23:59:59 Brasília time and skip weekends and national holidays. For state or city holidays, pass your own: `lgpdincidents.New(func(cfg *lgpdincidents.Config){ cfg.Holidays = holidays })`, where `holidays` is a configured `brazilholidays.New(...)`.

## Usage

```go
inc := lgpdincidents.From(r)

leak, err := inc.Open(r, "Leaked backup", nil, lgpdincidents.Details{  // discovered now
	DataCategories: []string{"email", "password"},
})
inc.Assess(r, &leak, lgpdincidents.Relevant, "Rotated credentials")
inc.NotifyAnpd(r, &leak, "ANPD-123", nil, true)  // partial: complement due in 20 business days
inc.Complement(r, &leak, nil)
inc.NotifySubjects(r, &leak, nil)
inc.Close(r, &leak, "")                           // risk must be assessed

leak.IsPending(); leak.IsOverdue(); leak.IsComplementOverdue()
lgpdincidents.Overdue(r)                          // pending past due_at
lgpdincidents.ComplementOverdue(r)
inc.Forget(r, &old)                               // only after 5 years
inc.Deadline(discoveredAt)                        // the ANPD deadline
```

```bash
your-app lgpd:incidents-overdue
```

Every function returns an `error` (close before assessing, complement without a partial notice, deleting a record kept by law, query errors). Differences from the PHP package: no notifications or events (check `Overdue` from your own schedule), and Brasília time is a fixed -03:00.

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
