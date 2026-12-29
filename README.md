# Enron email analyzer

[![CI](https://github.com/tkareine/enron-email-analyzer/actions/workflows/ci.yaml/badge.svg)](https://github.com/tkareine/enron-email-analyzer/actions/workflows/ci.yaml)

Enron email analyzer, or **Analyzer API**, is a web service that reads
an [Enron email dataset] archive (a `.tar.gz` file) and reports the top
senders over HTTP.

Documentation:

- [Requirements](doc/requirements.md)
- [Design](doc/design.md)
- [OpenAPI description](doc/openapi-v1.yaml)

This is a hobby project for practicing developing a web service
implemented in [Golang].

## Run Analyzer API locally

Use [Docker Compose] to run the Analyzer API and a [PostgreSQL] server.
Docker Compose requires a Docker compatible container runtime.

Build and start containers with one Analyzer API replica:

```shell
make docker-up
# Alternatively: docker compose up --build --detach
```

The containers publish the following ports to the host OS:

| Container      | Ports     | Notes                                                   |
| -------------- | --------- | ------------------------------------------------------- |
| `postgres`     | 5432      | -                                                       |
| `analyzer-api` | 8080-8081 | Port range for 1-2 replicas; each replica uses one port |

By default, the Analyzer API container bind-mounts the
[archives](archives) directory for reading archives. All API operations
refer to files in that directory. The API treats it as an upload
directory (compare to a bucket prefix in an object store service).

See container logs:

```shell
docker compose logs --follow
```

Stop and remove containers:

```shell
make docker-down
# Alternatively: docker compose down
```

Start containers with two Analyzer API replicas:

```shell
docker compose up --build --detach --scale analyzer-api=2
```

## Using Analyzer API locally

First, get an Enron email archive (download
[here](https://www.cs.cmu.edu/~enron/enron_mail_20150507.tar.gz)) or use
the small fake archive already available in the [archives](archives)
directory.

Start a new analysis job:

```shell
curl -v --json '{"filename": "test-e2e-re-archive-v1.tar.gz"}' 'http://localhost:8080/start' | jq .
```

Response should be `202 Accepted`, containing a JSON body. For example:

```json
{
  "id": "07829139-c562-4b58-a5e7-177c31ea12b1",
  "filename": "test-e2e-re-archive-v1.tar.gz",
  "analysis_state": "ANALYZING"
}
```

See the current status of the latest job:

```shell
curl -v 'http://localhost:8081/status?count=1' | jq .
```

Response should be `200 OK`, containing a JSON body:

```json
{
  "analyses": [
    {
      "id": "07829139-c562-4b58-a5e7-177c31ea12b1",
      "filename": "test-e2e-re-archive-v1.tar.gz",
      "analysis_state": "COMPLETED",
      "messages_processed": 7,
      "messages_skipped": 0,
      "error": null,
      "created_at": "2026-12-28T22:57:14.766494Z",
      "finished_at": "2026-12-28T22:57:14.770199Z"
    }
  ]
}
```

Get the top 10 senders of the latest completed analysis job:

```shell
curl -v 'http://localhost:8081/top-senders' | jq .
```

Response should be `200 OK`, containing a JSON body:

```json
{
  "analysis_id": "07829139-c562-4b58-a5e7-177c31ea12b1",
  "filename": "test-e2e-re-archive-v1.tar.gz",
  "senders": [
    {
      "sender": "ada@re.invalid",
      "message_count": 3
    },
    {
      "sender": "albert@umbrella.invalid",
      "message_count": 3
    },
    {
      "sender": "ashley@re.invalid",
      "message_count": 1
    }
  ]
}
```

For API reference, see the [OpenAPI description](openapi-v1.yaml).

## Local development

Project's [Makefile](Makefile) provides targets for common tasks. See
the available targets with:

```shell
make
```

### Requirements

Local development requires a Unix environment.

Required software:

- [Docker runtime] (or compatible) and [Docker Compose]
- [Golang] (see minimum version in [go.mod](go.mod))
- [Bash] v5
- [jq]
- [curl]
- [GNU Make]

Optional software:

- [Staticcheck], for linting Go sources
- [Node.js] v26 and [npm], for running [Prettier] for formatting and
  linting Markdown, JSON, and Yaml files
- [shfmt], for formatting and linting Bash scripts
- [ShellCheck], for linting Bash scripts

### Run local build

Configure Analyzer API with environment variables:

```shell
cp .env.example.sh .env.sh
# Edit `.env.sh` to your liking
source .env.sh
```

Start the `postgres` container:

```shell
docker compose up --detach postgres
```

Build Analyzer API:

```shell
make build
```

Run Analyzer API:

```shell
./bin/analyzer-api
```

### Run tests

Run integration and unit tests:

```shell
make test
```

Run end-to-end tests:

```shell
make test-e2e
```

## Performance

Quick and dirty measurement of maximum memory usage:

```shell
docker compose up --detach postgres
make build
export ANALYZER_API_MAX_NUM_JOBS=10
export ANALYZER_API_LOG_LEVEL=INFO
# Use the `-v` option on Linux and `-l` option on macOS
/usr/bin/time -l ./bin/analyzer-api
```

In another terminal, request running 60 analysis jobs, separating each
request by 1 second, against the full Enron mail dataset
(`enron_mail_20150507.tar.gz`):

```shell
for i in {1..60}; do echo "i=$i"; curl --json '{"filename": "enron_mail_20150507.tar.gz"}' 'http://localhost:8080/start'; sleep 1; done
```

(Some requests will fail because of the limit of 10 concurrent jobs.)

Results on an Apple M2 Pro laptop:

- maximum physical memory usage (resident set size) is about 54.8 MiB
- analyzing the archive takes 7-10 seconds

## License

MIT. See [LICENSE.txt](LICENSE.txt).

[Bash]: https://www.gnu.org/software/bash/manual/bash.html
[Docker Compose]: https://docs.docker.com/compose/
[Docker runtime]: https://docs.docker.com/reference/cli/docker/
[Enron email dataset]: https://www.cs.cmu.edu/~enron/
[GNU Make]: https://www.gnu.org/software/make/manual/make.html
[Golang]: https://go.dev/doc/
[Node.js]: https://nodejs.org/docs/latest/api/
[PostgreSQL]: https://www.postgresql.org/docs/current/index.html
[Prettier]: https://prettier.io/docs/
[ShellCheck]: https://github.com/koalaman/shellcheck
[Staticcheck]: https://staticcheck.dev/docs/
[curl]: https://curl.se/docs/
[jq]: https://jqlang.org/manual/
[npm]: https://docs.npmjs.com/
[shfmt]: https://github.com/mvdan/sh
