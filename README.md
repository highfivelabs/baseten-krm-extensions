# baseten-krm-extensions

Kubernetes kinds for the Baseten configuration that Baseten's own Terraform
provider (`basetenlabs/baseten`) manages: models, their environments, and
secrets. Baseten publishes no Kubernetes operator.

By the numbers: `basetenlabs/baseten` 0.1.0 (MIT) has 2
resources. This repository adds **4 kinds** standing in for **2 of 2 (100%)**
of them, one part of `baseten_model` excepted (below).

**Readiness:** every kind is `fake`: proven against the fake API built from
`types.yaml` (`TestEveryKindOnFake`, and the rehearsal cassettes in
`hack/fake/cassettes`), not yet against the real API. The live tests wait on
a test workspace's API key (`hack/live/live.yaml`).

## How it works

The kinds are generated, not hand-written. `hack/gen/vendor.yaml` pins
Baseten's management API spec: the one Baseten serves at
`https://api.baseten.co/v1/spec`, as committed in its Go SDK
([basetenlabs/baseten-go](https://github.com/basetenlabs/baseten-go), MIT;
byte for byte the same file on 2026-12-04). It is fetched at build time,
never committed here.
[krm-rest-runtime](https://github.com/highfivelabs/krm-rest-runtime)'s generator
finds every resource the API exposes in a create/read/update/delete shape,
keeps those that stand in for a Terraform resource in the gap list
(`hack/gen/terraform-gaps.json`), and writes:

- `types.yaml`: per kind, its API calls, path parameters and Terraform equivalents
- `config/crds/`: one CRD per kind, its spec the API's request body
- `zz_generated.report.md`: the full list

One generic manager (`cmd/manager`) runs every kind on krm-rest-runtime's
reconciler: it creates the resource, reads it back every 10 minutes and puts
back anything changed outside Kubernetes, and deletes it with the object.
Spec fields keep Baseten's own names, so the API reference applies field for
field. Path parameters are spec fields too.

Field descriptions come from the spec, which is MIT (`NOTICE` gives the
attribution); none come from the Terraform provider.

Hand corrections to the automatic matching are in `vendor.yaml`'s
`overrides`: `map` splits `baseten_model` into the model and its
environments and `baseten_secret` into the default team's and a named
team's secrets; `readFrom` finds a secret in its list (the API has no GET of
one); `updates` replaces a secret's value with the same upserting POST that
makes it; `idFrom` takes a model's ID from the create's `{model, deployment}`
answer and names secrets and environments by their names.

## Install

```sh
kubectl kustomize config/default | KO_DOCKER_REPO=<registry> ko resolve -f - | kubectl apply --server-side -f -
```

Then, in each namespace that manages Baseten, a Secret with `apiKey` (a
workspace API key with management scope) and a Connection named `default`
(`config/samples/connection.yaml`). The manager sends it as
`Authorization: Bearer <apiKey>`, the scheme Baseten's spec and SDK use; the
API also takes the older `Api-Key <apiKey>`. The base URL is
`https://api.baseten.co`: the API's paths carry their own `/v1`. Objects use
the Connection unless `spec.connectionRef.name` names another. Secret values
go in a Kubernetes Secret, not the spec: `spec.secretRefs: {<field>: {name,
key}}` fills that body field.

To run only some API groups, install those groups' CRDs from `config/crds`
and pass `--groups` to the manager.

A secret, and a model with a staging environment:

```yaml
apiVersion: secret.baseten.hfl.dev/v1alpha1
kind: Secret
metadata:
  name: hf-access-token
spec:
  name: hf_access_token
  secretRefs:
    value: {name: hf-token, key: token}
---
apiVersion: model.baseten.hfl.dev/v1alpha1
kind: Model
metadata:
  name: llm
spec:
  source:
    kind: library_listing
    lab_display_name: <publisher>
    user_defined_listing_id: <listing>
---
apiVersion: model.baseten.hfl.dev/v1alpha1
kind: ModelEnvironment
metadata:
  name: llm-staging
spec:
  name: staging
  fieldRefs:
    modelID: {kind: Model, name: llm}
```

## Kinds

| Kind | Terraform equivalent | Shape | Read |
| --- | --- | --- | --- |
| `model.baseten.hfl.dev/v1alpha1` `Model` | `baseten_model` | crud | `GET /v1/models/{model_id}` |
| `model.baseten.hfl.dev/v1alpha1` `ModelEnvironment` | `baseten_model` (its `environments`) | crud | `GET /v1/models/{model_id}/environments/{env_name}` |
| `secret.baseten.hfl.dev/v1alpha1` `Secret` | `baseten_secret` | crud | `GET /v1/secrets` (found by `name`) |
| `team.baseten.hfl.dev/v1alpha1` `TeamSecret` | `baseten_secret` (with `team_id`) | crud | `GET /v1/teams/{team_id}/secrets` (found by `name`) |

**Notes.** A `Model` is made by `POST /v1/models` from a `source`: a fork of
a library listing (`kind: library_listing`), or a `model_archive` whose
format the server builds from its config alone (BIS-LLM: `deployment.config`
and no `s3_key`). What `baseten_model` does beyond that, pushing a Truss
directory, is not covered: that push uploads an archive to S3 with the
short-lived AWS credentials `POST /v1/prepare_model_upload` issues, which the
manager does not do. `source` is sent only by the create; a changed source
is not applied (delete and recreate the object). A `ModelEnvironment`'s
`modelID` can come from a `Model` object (`spec.fieldRefs`); the API cannot
delete a model's `production` environment, which exists with every model.
Baseten never returns a secret's value: a value changed outside Kubernetes
is not seen, and a changed `value` is written again. A
secret's name is its identity, set by the create only. `Secret` belongs to
the API key's primary team; `TeamSecret` to the team its `teamID` names.

## For agents (MCP)

`cmd/mcp` serves this repository's kinds over the Model Context Protocol
(stdio), from `types.yaml`, `config/crds` and the live tests' records.
`.mcp.json` registers it, so an agent session opened in this repository has
it without setup. Elsewhere, run it from the repository root:

```sh
go run ./cmd/mcp
```

Its tools: `list_kinds`, `find_kinds_for_terraform`, `describe_kind` (every
field, the REST calls, the live record), `example` (the live-tested spec
where there is one), `validate_manifest` (the CRD schema, as the API server
checks it) and `plan_on_fake` (the controller run against the fake API, with
every REST call it makes). Nothing it does reaches the real API.
krm-rest-runtime's README ("For agents") has the details.

## Regenerate

```sh
hack/gen/generate.sh             # needs python3 + pyyaml, and krm-rest-runtime beside this repo
go test ./...
```

To move to a newer spec: point `hack/gen/vendor.yaml`'s `specs[0].url` and
`hack/gen/fetch-specs.sh` at a newer baseten-go commit, delete
`hack/gen/specs/`, run `hack/gen/generate.sh`, and commit what changes.

## Licence

Apache-2.0 (`LICENSE`). The pinned spec is Baseten's, MIT (`NOTICE`).
