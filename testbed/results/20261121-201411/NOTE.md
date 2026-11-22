# Note on this run

Superseded by the next run in `results/`. Two known problems, kept here as evidence:

- Go chat numbers show the store's rollback-journal fsyncs (fixed the same day with WAL, ADR 0013 update).
- The "4 concurrent 16 MiB files" rows measured the per-contact limit of 2 incoming transfers (18 refusals each).
