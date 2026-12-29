# Enron email analyzer: design

A web service implemented in [Golang] that reads an Enron email archive
(`.tar.gz`) and reports the top senders over HTTP. Each read is an
_analysis_, persisted in [PostgreSQL] v19.

See [Requirements].

## Architecture

A [C4 container diagram] (in [Mermaid][Mermaid diagrams syntax reference]):

```mermaid
C4Container
    title C4 Container diagram for Enron email analyzer

    Person(client, "API client")

    Container_Boundary(c_eea, "Enron email analyzer") {
        Container(analyzer_api, "Analyzer API", "Golang", "Implements domain logic")
        ContainerDb(database, "Database", "PostgreSQL", "Stores analyses")
        Container(archive_dir, "Archive directory", "File system directory", "Uploaded email archives for input. Can be replaced with an object store. Read-only for the API.")
    }

    Rel(client, analyzer_api, "Uses", "HTTP")
    Rel(analyzer_api, database, "Read/write analyses", "pgx")
    Rel(analyzer_api, archive_dir, "Read email archive", "file system operations")

    UpdateLayoutConfig($c4ShapeInRow="2", $c4BoundaryInRow="1")
```

An Analyzer API process consumes an email archive by analyzing it in an
analysis job, running in the background. An analysis job reads the email
archive in a streaming manner, keeping and updating total metrics
in-memory, and updating metrics to the database periodically.

## Decisions

| Decision                                                   | Reason                                                                     |
| ---------------------------------------------------------- | -------------------------------------------------------------------------- |
| Postgres holds all analysis state and results              | Any API replica can serve any request                                      |
| Many analyses may be active at once                        | Analyses are independent, and may read different archives                  |
| `POST /start` takes an archive filename, not a path        | API clients can't read files outside `ANALYZER_API_ARCHIVE_DIR`            |
| `/top-senders` defaults to the latest _completed_ analysis | The response keeps working during a new analysis job or after a failed one |
| Every message file counts, including duplicate copies      | Most literal reading of "total number of messages processed"               |
| Analyses aren't resumed after a crash                      | Running an analysis job is relatively short, so starting again is simpler  |

## Analyzer API

The [OpenAPI description] is the source of truth for the HTTP API:
endpoints, parameters, request and response bodies, and status codes.
This section describes only its behavior.

If an unexpected database client error occurs while handling a request,
the response is `500`, except in the readiness check.

### `POST /start`

Example request:

```shell
curl --json '{"filename": "enron_mail_20150507.tar.gz"}' 'http://localhost:8080/start'
```

The `filename` parameter names a file directly inside
`ANALYZER_API_ARCHIVE_DIR`. See the _Configuration_ section for the
files the API rejects.

The API opens the file, and checks its gzip header and first tar entry,
before inserting the row for the analysis. Thus, rejected requests leave
no state behind. Corruption found later marks the analysis as `FAILED`.

The API process accepts the request only if it has less than
`ANALYZER_API_MAX_NUM_JOBS` analysis jobs currently.

### `GET /status` and `GET /top-senders`

Both endpoints order analyses by `created_at DESC, id`. Thus, the latest
completed analysis in `GET /top-senders` is the first `COMPLETED` one in
that order.

Example requests:

```shell
curl 'http://localhost:8080/status?analysis_id=adc3d042-1a2e-40ec-a67e-9f7116554027'
curl 'http://localhost:8080/top-senders'
```

### Health checks

The liveness check doesn't use the database, but the readiness check
pings it. The process starts serving HTTP only after database migration
has finished.

## Domain terms

- **Archive:** A `.tar.gz` file inside `ANALYZER_API_ARCHIVE_DIR`

- **Message:** Every regular file in an archive

- **Sender:** The first `From:` header, using the text inside `<…>` if
  present, trimmed and lowercased. Each invalid UTF-8 byte and each NUL
  byte is replaced with the Unicode replacement character (U+FFFD),
  because Postgres `text` rejects them. Some sender addresses are
  damaged in the archives, such as `.ward@enron.com`; they are counted
  as they appear.

- **Fatal error:** An error that causes the service to crash.

- **Non-fatal error:** An error that the service can handle gracefully.

## Domain rules

- **Message read limit:** Stop at the end of `From:` or the end of the
  headers, and never read more than 64 KiB of a message. If no `From:`
  was found, skip the message.

- **Sender read limit:** Skip a message having a `From:` header longer
  than 512 bytes

- **Tolerant parsing:** Don't reject header lines without a colon. Thus,
  don't use `net/mail.ReadMessage` in Golang's stdlib (it rejects header
  lines without a colon).

- **Bad archive:** The analysis job fails. After the last tar entry, the
  job drains the gzip stream, because the checksum of the archive is at
  the end.

Count a skipped message as processed.

## Analysis job lifecycle

```mermaid
flowchart TD
    A[POST /start] -->|Start analysis| B(ANALYZING)
    B --> C{Any non-fatal error?}
    C -->|No| D[COMPLETED]
    C -->|Yes| E[FAILED]
```

Analyzer API runs an analysis job in the background using one goroutine.

In the `ANALYZING` state, the job streams the archive and counts senders
in its own map. The job uses the application's context, not the
request's. Approximately once a second, the job updates the message
counts and `heartbeat_at`.

Upon entering the `COMPLETED` state, the job uses a database transaction
to bulk-insert the sender counts with `COPY` and sets the final totals.
Partial rankings are never visible.

When encountering a non-fatal error, the job stops and marks its
analysis as `FAILED`, together with a general message in the `error`
column. If the archive is corrupted, the message also tells how. The API
logs the detailed message.

Non-fatal errors are:

- Graceful shutdown: See the _Analyzer API shutdown_ section

- Archive is detected to be corrupted

- Unexpected database client error: If the job can't mark its analysis as
  `FAILED`, because the database is unavailable, the sweeper does it
  later. See the _Stale analysis sweeper background job_ section.

- Stale job detection: The job detects it has become stale by not
  finding its analysis row to update by querying `where id = $1 and
analysis_state = 'ANALYZING'`. See the _Stale analysis sweeper
  background job_ section.

## Database

Analyzer API uses `analyzerapidb` as the name of the logical database.

Analyzer API uses two database users:

- `analyzeradmin` for database migrations, having all privileges on the
  database

- `analyzerapp` for client workflows

### Database schema

Showing most relevant database objects:

```sql
create type analysis_state as enum ('ANALYZING', 'COMPLETED', 'FAILED');

create table analysis (
  id                 uuid primary key default gen_random_uuid(),
  filename           text not null check (char_length(filename) > 0),
  analysis_state     analysis_state not null default 'ANALYZING',
  messages_processed bigint not null default 0 check (messages_processed >= 0),
  messages_skipped   bigint not null default 0 check (messages_skipped >= 0),
  error              text check (char_length(error) > 0),
  created_at         timestamptz not null default now(),
  heartbeat_at       timestamptz not null default now(),
  finished_at        timestamptz
);

create index analysis_created_at
  on analysis (created_at desc, id);

create table analysis_sender (
  analysis_id   uuid   not null references analysis (id) on delete cascade,
  sender        text   not null check (char_length(sender) > 0),
  message_count bigint not null check (message_count > 0),
  primary key (analysis_id, sender)
);

create index analysis_sender_top
  on analysis_sender (analysis_id, message_count desc, sender);

create index analysis_analyzing_heartbeat
  on analysis (heartbeat_at)
  where analysis_state = 'ANALYZING';
```

## Stale analysis sweeper background job

Each Analyzer API process periodically runs a sweeper background job for
detecting stale jobs. An analysis job becomes stale if it hasn't updated
its heartbeat within 30 seconds.

If an Analyzer API process crashes, all its analysis jobs in `ANALYZING`
state are detected as stale by another Analyzer API process. This is a
form of crash recovery.

The sweeper runs once at process start, and then every 10 seconds with
±20% random jitter, so that many API processes don't sweep in lockstep.
The sweeper stops when the API process shuts down.

The API implements sweeper as a single idempotent SQL statement. The
statement uses the database clock, so clock skew between API processes
doesn't matter:

```sql
update analysis
set analysis_state = 'FAILED',
    error          = 'analysis job stopped sending heartbeats',
    finished_at    = now()
where analysis_state = 'ANALYZING'
  and heartbeat_at < now() - interval '30 seconds'
returning id;
```

The sweeper logs each returned `id` at warning level.

If a sweep fails because of a database client error, the sweeper logs
the error and tries again at the next sweep.

Many processes may sweep at the same time. Row locks make sure each
stale analysis is marked `FAILED` exactly once.

## Analyzer API shutdown

When an API process receives SIGTERM or SIGINT the first time, the
process stops all its analysis jobs in `ANALYZING` state and marks them
as `FAILED`. The process starts an internal timeout of 30 seconds to
exit cleanly; if the timeout is unmet, the process crashes.

Receiving SIGTERM or SIGINT the second time causes the API process to
crash immediately without further processing.

## Dataset measurements

Measured from `enron_mail_20150507.tar.gz`:

| Measurement                                         | Value            |
| --------------------------------------------------- | ---------------- |
| Compressed size / total message size                | 443 MB / 1.42 GB |
| Messages                                            | 517,401          |
| Largest message / largest header block              | 2 MB / 96 KB     |
| Furthest end of a `From:` line                      | byte 223         |
| Header lines without a colon                        | 53               |
| Messages distinct by date, sender, subject and body | 255,180          |
| Distinct `Message-ID` values                        | 517,401          |

Because every `Message-ID` is unique, it can't be used to detect duplicates.

## Components

| Package             | Responsibility                                                     |
| ------------------- | ------------------------------------------------------------------ |
| `cmd/analyzer-api`  | Config, wiring, graceful shutdown                                  |
| `internal/analyze`  | Analysis: `io.Reader` in, sender counts out                        |
| `internal/api`      | HTTP handlers and JSON                                             |
| `internal/apitest`  | Test helpers: integration test setup, API requests, and assertions |
| `internal/database` | Postgres queries (`pgx`) and embedded migrations                   |
| `internal/domain`   | Domain types used between internal packages                        |
| `internal/fixture`  | Test helpers: input data built in-memory                           |
| `internal/job`      | Run lifecycle: progress, completion, failure, stale analysis sweep |

## Configuration

| Environment variable              | Purpose                                                                                |
| --------------------------------- | -------------------------------------------------------------------------------------- |
| `ANALYZER_API_PORT`               | HTTP port                                                                              |
| `ANALYZER_API_ARCHIVE_DIR`        | Directory containing archive files, treated as read-only                               |
| `ANALYZER_API_ADMIN_DATABASE_URL` | Postgres connection string for the `analyzeradmin` user                                |
| `ANALYZER_API_APP_DATABASE_URL`   | Postgres connection string for the `analyzerapp` user                                  |
| `ANALYZER_API_MAX_NUM_JOBS`       | Maximum number of allowed analysis jobs, per process; defaults to `GOMAXPROCS`         |
| `ANALYZER_API_LOG_LEVEL`          | Minimum level of log messages: `DEBUG`, `INFO`, `WARN`, or `ERROR`; defaults to `INFO` |

To read files from `ANALYZER_API_ARCHIVE_DIR`, the Analyzer API rejects
the following:

- Filenames that are empty, equal to `.` or `..`, or contain a path
  separator

- Any file that's not a regular file, but allow relative symlinks that
  point within the directory

- Any file outside the directory (use Go's `os.Root`)

## Deployment

To run locally for development and testing purposes, use Docker Compose,
which builds and runs Analyzer API and runs Postgres. Compose
bind-mounts the `archives` directory as read-only as
`ANALYZER_API_ARCHIVE_DIR`, and uses `appdata/postgres` as Postgres data
directory.

To deploy to a cloud environment, run Analyzer API container image via a
managed service (in Kubernetes, a Deployment is suitable). Each Analyzer
API replica needs a read-only access to the same volume that serves as
`ANALYZER_API_ARCHIVE_DIR`; see _Known limitations_ for considering to
develop the API to support reading archives from an object store
service. Use a managed service to run the Postgres server.

## Testing

Each integration test suite runs an Analyzer API HTTP server in-memory,
using Go's `net/http/httptest.Server`, and uses [Testcontainers for Go]
to have a dedicated Postgres server.

The names of logical databases used in tests end with `test`.

Integration tests cover the HTTP endpoints and their responses, and the
analysis job lifecycle, as specified in this document and the [OpenAPI
description]. They reside beside the package they test, in an external
test package (such as `api_test`).

Unit tests cover edge cases. Avoid using mocks.

Each integration and unit test gets the input data it needs from a
function that builds the requested input, in-memory. Functions shared
among test suites reside in the `internal/fixture` package.

An end-to-end test covers the happy path of the following workflow:

1. start analysis (`POST /start`)
2. get analysis status until the analysis is completed (`GET /status`)
3. get top-senders (`GET /top-senders`)

The end-to-end test runs the Docker Compose environment with a temporary
database, using a small archive in `archives/`.

## Known limitations

- API authentication is not implemented

- There's no data retention policy

- For cloud deployment, consider reading archive files from a managed
  object store service. This increases complexity and makes it harder to
  write integration tests.

- No automatic test detects drift between the [OpenAPI description] and
  its implementation

[C4 container diagram]: https://c4model.com/diagrams/container
[Golang]: https://go.dev/doc/
[Mermaid diagrams syntax reference]: https://mermaid.js.org/intro/syntax-reference.html
[OpenAPI description]: openapi-v1.yaml
[PostgreSQL]: https://www.postgresql.org/docs/current/index.html
[Requirements]: requirements.md
[Testcontainers for Go]: https://golang.testcontainers.org/
