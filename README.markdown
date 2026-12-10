# data-info

data-info is the Discovery Environment's HTTP API for the iRODS data store:
stat and listing, uploads and downloads, permissions and sharing, tickets,
metadata and AVUs, and the asynchronous move, delete and restore jobs.

This branch holds the Go rewrite. The Clojure service it replaces is on `main`
and stays there until cutover — see `docs/` for what the port preserves
deliberately and what it changes.

## Building and running

```
go build ./cmd/data-info
./data-info --config /etc/iplant/de/data-info.yml
```

`go test ./...` runs the unit and golden-fixture suites; they need no iRODS or
catalog. The integration suites are behind a build tag and refuse to run
without an explicitly scratch-marked root — see `internal/irodsit`.

## Configuration

A YAML file, given with `--config` and defaulting to
`/etc/iplant/de/data-info.yml`. `conf/go/data-info.yml.sample` is a complete,
commented example, and a test asserts it still loads.

Values are resolved as yaml < dotenv < environment, so every setting has a
`DISCOENV_`-prefixed override and no secret has to be written to a file:
`DISCOENV_IRODS_PASSWORD`, `DISCOENV_ICAT_PASSWORD` and `DISCOENV_AMQP_URI`
are the ones that matter.

`GET /admin/config` reports the resolved configuration under the flat
`data-info.*` property names the Clojure service used, with the same masking,
so the two can be diffed.

## API documentation

An interactive Swagger UI is served at `/docs/`, and the Swagger 2.0 document at
`/swagger.json`. data-info isn't exposed outside the cluster, so reach it with a
port-forward:

```bash
kubectl -n <namespace> port-forward svc/data-info 60000:80
```

then open <http://localhost:60000/docs/>. "Try it out" sends real requests as whatever
`user` you give it, so mutating endpoints really change the Data Store.

The document is `internal/apidocs/swagger.json`, maintained by hand. It started as the
Clojure service's own `/swagger.json`. `TestSpecCoversRoutes` fails when the router and the
document disagree about which operations exist, so add or remove an operation in both places.
The test doesn't check parameters or schemas.
