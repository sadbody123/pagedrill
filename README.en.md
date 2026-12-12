# PageDrill

**Turn technical notes into hands-on learning projects you can edit, run and share.**

[简体中文](README.md) · [Package guide](docs/LEARNING_PACKS.md) · [Contributing](CONTRIBUTING.md) · [Technical preview](docs/PREVIEW.md)

Try a query that finds everyone who scored at least 70, including two people with the same name. PageDrill runs it against two SQLite datasets on your machine. Practice with feedback, take a separate posttest, then come back for a new task seven days later. The built-in SQL project works offline without an account or API key.

![PageDrill project and learning stages](docs/images/ui-real-projects.png)

## Try it locally

Build requirements: **Go 1.26+ and Node.js 24**. The built application needs only its Go binary and a browser, with no Python, Node backend or desktop runtime.

```sh
git clone https://github.com/sadbody123/pagedrill.git
cd pagedrill
npm ci
npm run web:build
```

Run `build/bin/server.exe` on Windows or `./build/bin/server` on macOS/Linux. Open the printed loopback URL, normally `http://127.0.0.1:17373`. Alternatively, use `npm run web:serve` after building the frontend. The current UI and reference package are in Chinese; translation contributions are welcome.

1. Open the SQL project and start its pretest.
2. Submit a query for real execution in an isolated SQLite worker.
3. Read short lessons and try queries before committing a practice response.
4. Take a separate posttest and return for the seven-day review.
5. Export a ZIP for someone else to import, edit and rerun. Personal responses are exported separately.

<details>
<summary>View the SQL interface running against the real HTTP backend</summary>

![SQL learning project](docs/images/ui-real-first-task.png)

Captured from the no-key browser test; not evidence of educational effectiveness.

The [supplementary acceptance record](docs/UI_ACCEPTANCE_2026-10-31.md) covers a complete live-model journey, process restart, Chromium/WebKit touch emulation and native 200% browser zoom. Physical keyboards and screen-reader speech remain untested.
</details>

## What is implemented

- Six SQL skills, 30 questions, two scoring datasets per question. No model needed for learning or grading.
- Separate pretest, practice, posttest and delayed review. Hints, reading and independent passes are distinct records; no uncalibrated mastery percentages.
- Reviewed packages may skip practice after independent pretest evidence and prerequisites. The included package still needs human pedagogical review and therefore uses the full route by default.
- Versioned JSON/Markdown/ZIP projects with source locations, licenses, editable fixtures and graders. Importing content never imports another machine's review decision or learner history.
- Personal PDF/PPTX/DOCX/Markdown/TXT material can use the existing retrieval/model workflow and export an explicitly unverified self-check draft. Generation requires a configured model.
- SQLite persistence, idempotent submissions, restart recovery and existing long-running job cancellation/retry/checkpoints.
- Existing courses, records, PPTX and the Wails entry point remain compatible. Historical scores are marked as legacy and are not transferred into new package evidence.

Go + Eino + SQLite/FTS5 own all business logic. React + TypeScript + Vite provide the interface. A generated OpenAPI client drives the new local Web entry point; Node is build tooling only. PPTX is an additional export, not the main product.

## Modify a package

See [`examples/sql-foundations`](examples/sql-foundations). Replace `server` with your executable path:

```sh
server pack validate examples/sql-foundations
server pack check examples/sql-foundations
# Edit lessons/*.md and increment the manifest version, then:
server pack rehash examples/sql-foundations
server pack import examples/sql-foundations
server pack export CONTENT_HASH sql.zip
```

Validation and passing reference queries do not constitute human review. [The package guide](docs/LEARNING_PACKS.md) explains the explicit review declaration, format and scoring limits. Contributions can be explanations, translations or counterexamples, without changing agent code.

## Privacy and limits

The server binds only to loopback and checks session credentials, Host and Origin. It is not a hosted multi-user service. Cloud processing of personal libraries requires explicit authorization; credentials stay in the system credential store.

Packages contain inspectable answer keys and are intended for self-study, not secure exams. Finite fixtures do not prove SQL equivalence on all possible databases. The runner supports a restricted read-only SQLite subset and is not a general code sandbox.

Generated content stays unverified; string matching against an AI-generated answer never updates mastery. Historical BKT is retained as an experiment. A full live-model run used four original SQL Markdown files. Other formats, pedagogical review, interviews, cross-device trials and actual retention remain open.

The [validation plan](docs/VALIDATION_PLAN.md) starts with 8–12 observed users and then a 20–30 person trial. Expansion depends on independent completion, repeated use and substantive contributions.

## Development

```sh
npm run api:generate
npm run frontend:typecheck
npm run frontend:test
npm run frontend:build
go test ./...
go vet ./...
npm run frontend:e2e:http
npm run frontend:e2e:mobile
```

Install browsers with `npx playwright install chromium webkit` first. The HTTP browser test starts the real Go backend and SQL worker. Legacy mocked Wails interaction tests remain separate. External changes go through forks and pull requests reviewed by [@sadbody123](https://github.com/sadbody123). See [CONTRIBUTING.md](CONTRIBUTING.md).

Code: [AGPL-3.0-only](LICENSE). Original SQL lessons, tasks and synthetic data: [CC BY 4.0](examples/LICENSE). Linked sources retain their own licenses and attribution.
