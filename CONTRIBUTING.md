# Contributing

Detent is intentionally small. Before adding a framework, daemon, database, or
plugin boundary, show the present requirement it solves.

Run the full local check before opening a change:

```sh
just test
```

User-facing changes should include desktop and narrow-width browser evidence.
Control-plane changes should include focused tests and preserve the boundary
that Detent never invokes a shell or runs arbitrary user-supplied commands.
