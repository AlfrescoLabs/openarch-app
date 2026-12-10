# openarch-app

> [!IMPORTANT]
> **Not an official Hyland product.** openarch-app, App for OpenArch and the CLI for OpenArch are not Hyland OpenArch. They are in the [AlfrescoLabs](https://github.com/AlfrescoLabs) organization on GitHub because Hyland does not officially support them. Hyland OpenArch itself is at [github.com/hyland/OpenArch](https://github.com/hyland/OpenArch).

A plugin for the [CLI for OpenArch](https://github.com/AlfrescoLabs/openarch-cli) to install and operate App for OpenArch with Docker Compose. App for OpenArch adds Alfresco and Nuxeo ingesters, a RAG service and a UI to Hyland OpenArch. It runs with local models on Docker Model Runner, or on another OpenAI-compatible model server such as Ollama or llama.cpp.

The plugin wraps the upstream [content-lake-app-deployment](https://github.com/AlfrescoLabs/content-lake-app-deployment) repository at a pinned commit.

The sources it supports, and how each keeps its permissions, are in the [sources matrix](docs/sources.md).

## Status

In development. Every command of the first version works: `doctor`, `init`, `models pull`, `up`, `status`, `logs`, `smoke-test`, `sync`, `alfresco-module`, `alfresco-prepare`, `down` and `version`. `upgrade` moves a setup to the upstream commit of a newer release.

## Install

With Homebrew (macOS and Linux) or Scoop (Windows). Both also install `openarch`, the CLI for OpenArch:

```sh
brew install AlfrescoLabs/tap/openarch-app

scoop bucket add alfrescolabs https://github.com/AlfrescoLabs/scoop-bucket
scoop install openarch-app
```

Check it with `openarch plugin list` and `openarch app version`. Update later with `brew upgrade openarch-app` or `scoop update openarch-app`.

Without a package manager, download the archive for your system from the [releases page](https://github.com/AlfrescoLabs/openarch-app/releases): Linux, macOS and Windows, on amd64 or arm64. Put `openarch-app` on your `PATH`, next to `openarch` (the CLI for OpenArch, 0.5.2 or later).

```sh
VERSION=0.8.0
OS=linux        # or darwin, windows
ARCH=amd64      # or arm64
curl -LO "https://github.com/AlfrescoLabs/openarch-app/releases/download/v$VERSION/openarch-app_${VERSION}_${OS}_${ARCH}.tar.gz"
curl -LO "https://github.com/AlfrescoLabs/openarch-app/releases/download/v$VERSION/checksums.txt"
sha256sum --ignore-missing -c checksums.txt     # on macOS: shasum -a 256 --ignore-missing -c checksums.txt
tar xzf "openarch-app_${VERSION}_${OS}_${ARCH}.tar.gz"
sudo mv openarch-app /usr/local/bin/
openarch app version
```

On Windows, download the `.zip` archive, unblock it (Properties, Unblock), and put `openarch-app.exe` in a folder on your `PATH`. Do not name that folder `openarch-app`: `openarch app init` creates its setup folder with that name. The binaries are not signed with an Apple or Microsoft certificate: when a browser downloaded the file, run `xattr -d com.apple.quarantine openarch-app` once on macOS.

`checksums.txt` is signed with [cosign](https://docs.sigstore.dev/) by the release workflow (keyless, with the GitHub Actions identity), and each archive has an SBOM (`.sbom.json`, SPDX):

```sh
curl -LO "https://github.com/AlfrescoLabs/openarch-app/releases/download/v$VERSION/checksums.txt.sigstore.json"
cosign verify-blob checksums.txt \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/AlfrescoLabs/openarch-app/.github/workflows/release.yml@refs/tags/v$VERSION" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Run it

Put `openarch-app` on `PATH`. The CLI for OpenArch then runs it as a plugin:

```sh
openarch app doctor
openarch app init
cd openarch-app
openarch app models pull
openarch app up
openarch app smoke-test
openarch app down
```

`doctor` checks Docker, Docker Compose, Docker memory for the sources, Git, Docker Model Runner and its models (one test embedding, and the llama.cpp backend must not be in error), free ports, and the CLI for OpenArch 0.5.2 or later.

`init` creates the setup folder `./openarch-app`: it fetches upstream at the pinned commit with Git, writes random secrets to `.env.local`, and adds an `openarch` context named `app` for the bundled Hyland OpenArch. `up` builds the images on the first start, waits until every service is healthy, and prints the endpoints. `down` keeps the data.

`--model-url` uses another OpenAI-compatible model server instead of Docker Model Runner, such as Ollama or llama.cpp. Give its URL as this machine sees it, without a path (the services add `/v1`), and name the models as that server knows them. The embedding model must make vectors of 1024 dimensions, such as `mxbai-embed-large`: Hyland OpenArch searches only vectors of that size, so with a smaller model the documents are stored but every search fails.

```sh
ollama pull mxbai-embed-large
ollama pull qwen2.5
openarch app doctor --model-url http://localhost:11434 --embedding-model mxbai-embed-large --llm-model qwen2.5
openarch app init --model-url http://localhost:11434 --embedding-model mxbai-embed-large --llm-model qwen2.5
```

With `--model-url`, `doctor` asks the server instead of `docker model`: its model list, and one embedding, to check the 1024 dimensions. `models pull` and the model check of `up` leave the models to you. The services reach a server on this machine at `host.docker.internal`. Docker Desktop forwards that to `localhost`; without Docker Desktop, on Linux, the server must also listen on the Docker bridge, for example with `OLLAMA_HOST=0.0.0.0` for Ollama.

llama.cpp serves both models from one URL in router mode, with embeddings turned on for the embedding model:

```ini
# presets.ini
[mxbai-embed-large]
model = /path/to/mxbai-embed-large.gguf
embeddings = true

[qwen2.5]
model = /path/to/qwen2.5.gguf
```

```sh
llama-server --models-preset presets.ini --port 8085
openarch app init --model-url http://localhost:8085 --embedding-model mxbai-embed-large --llm-model qwen2.5
```

The checks were tested with llama.cpp 0.7.0 on macOS with Docker Desktop. Ollama and Linux are not tested yet.

`--openarch-port` publishes the bundled Hyland OpenArch on another host port than 8090, for example when a workspace of the CLI for OpenArch already uses 8090. `doctor` takes the same flag.

`--alfresco` and `--nuxeo` say how many instances of each source the setup runs (default: one Alfresco). A setup has at most two Alfresco instances and one Nuxeo:

```sh
openarch app init                          # one Alfresco
openarch app init --alfresco 2             # two Alfresco instances
openarch app init --alfresco 1 --nuxeo 1   # one Alfresco and one Nuxeo
openarch app init --alfresco 0 --nuxeo 1   # one Nuxeo
```

`--sample-ui` adds the upstream sample UI. It asks questions across every source of the setup, with one login per source, and the proxy serves it at `http://127.0.0.1/`:

```sh
openarch app init --alfresco 1 --nuxeo 1 --sample-ui
openarch app init --alfresco 2 --sample-ui --alfresco-name "Branch" --alfresco-name "Head Office"
```

With two Alfresco instances, `--alfresco-name` gives each one the name that the sample UI shows (default: `Alfresco 1` and `Alfresco 2`).

`--filesystem` adds a folder of this machine as a source. The stack mounts it read-only. `--filesystem-reader` names a user who can read its files, once for each user, and `--filesystem-everyone` lets every user read them. A user logs in to Alfresco or Nuxeo, and the same user name counts for the files. Groups do not work for this source. Nothing syncs by itself: `sync` reads the folder, so run it again after the files change:

```sh
openarch app init --filesystem ~/Documents/shared --filesystem-reader jim --filesystem-reader dwight
openarch app up
openarch app sync
```

`--cmis-env` adds a CMIS 1.1 repository as a source. The file holds `KEY=value` lines: `CMIS_URL` as the containers reach it, `CMIS_USERNAME`, and any other `CMIS_*`, `RAG_SECURITY_CMIS_*` or `CONNECTOR_ROOTS` key of upstream. `init` refuses other keys and `CMIS_ACL_FALLBACK=public`. The password is `CMIS_PASSWORD` in the file, or the variable `OPENARCH_APP_CMIS_PASSWORD`, or the first line of stdin with `--cmis-password-stdin`, or a prompt:

```sh
cat > cmis.env <<'EOF'
CMIS_URL=http://host.docker.internal:8080/alfresco/api/-default-/public/cmis/versions/1.1/browser
CMIS_USERNAME=reader
CMIS_ROOT_PATH=/Sites/sales/documentLibrary
EOF
openarch app init --cmis-env cmis.env
openarch app up
openarch app sync
```

The readers of each document come from its CMIS permissions. Users and everyone count, groups do not: the RAG service does not look up groups for this source.

`--cmis-env` and `--filesystem` work together in one setup. The RAG service then answers from the CMIS repository, the folder and the other sources, each with its own readers, and `sync` reads both:

```sh
openarch app init --cmis-env cmis.env --filesystem ~/Documents/shared --filesystem-reader jim
openarch app up
openarch app sync
```

Neither works with `--alfresco 2 --sample-ui`, because that sample UI does not find their documents.

`doctor` takes the same flags. There, `--filesystem` and `--cmis` take no value: they add the port and memory of each source.

<a id="more-connector-sources"></a>**More connector sources.** `--sources` reads a YAML list of sources instead of `--cmis-env` and `--filesystem`. A setup can have several folders, each with its own readers, and one CMIS repository, 8 sources at most:

```yaml
sources:
  - type: cmis
    id: sales                  # source id: a-z, 0-9 and -, 1 to 40 characters, unique
    env: cmis-sales.env        # the same keys as --cmis-env
  - type: filesystem
    id: contracts
    path: ~/Documents/contracts
    readers: [jim, dwight]     # or: everyone: true
  - type: filesystem
    id: hr
    path: ~/Documents/hr
    readers: [toby]
```

```sh
openarch app doctor --sources sources.yaml
openarch app init --sources sources.yaml
openarch app up
openarch app sync                    # every source, in the order of the file
openarch app sync --source contracts # one source
```

Relative paths in the file start at its folder. The `id` is the source id that the documents keep. Each source runs its own ingester: the first on port 9096, the next ones on 9097, 9098 and so on. `openarch-app.yaml` keeps the service and port of each source. The CMIS settings go to `.env.local` with the id in the key, for example `SOURCE_SALES_CMIS_PASSWORD`. `--sources` does not work with `--cmis-env`, `--filesystem` or `--alfresco 2 --sample-ui`. With more than one source, the JSON output of `sync` is an array.

`--alfresco-env` uses an Alfresco that you already run (25.x or later) instead of the bundled one. The plugin never changes that Alfresco. You install the repository module there yourself, and `up` checks it:

```sh
openarch app init --alfresco-env alfresco.env
openarch app alfresco-module ./alfresco-module   # the JAR and the steps for your Alfresco
openarch app up
```

For an Alfresco that runs with Docker Compose, `--alfresco-compose` points at its project folder instead, and the plugin prepares that Alfresco for you. `alfresco-prepare` builds the module, and ACA of the project's version with the App for OpenArch extension. It writes an override file, which mounts the module into the project's own repository, and shows the steps. With `--apply`, it installs that file in the project and recreates only the changed services. It never replaces an override file of yours: then it prints how to merge it:

```sh
OPENARCH_APP_ALFRESCO_PASSWORD=... openarch app init --alfresco-compose ~/alfresco
openarch app alfresco-prepare            # shows the changes, changes nothing
openarch app alfresco-prepare --apply    # makes them (back up Alfresco first)
openarch app up
```

To undo, run `openarch app alfresco-prepare --undo`. Do not only delete the override file: once the module is gone, Alfresco cannot read or update a node that still has a `cl:` aspect. `--undo` removes those aspects first. It works for `--alfresco-env` too: then it removes the aspects, and you remove the module.

With `--alfresco-env`, the file holds `ALFRESCO_URL` and `ALFRESCO_EVENT_BROKER_URL` as the containers reach them (for example `http://host.docker.internal:8180` and `tcp://host.docker.internal:61616`), an administrator login (`ALFRESCO_ADMIN_USER`, `ALFRESCO_ADMIN_PASSWORD`) and the broker login (`ACTIVEMQ_USER`, `ACTIVEMQ_PASSWORD`). It works with `--alfresco 1 --nuxeo 0`. `smoke-test` writes test users and folders into that Alfresco, so it needs `--yes` there. With Nuxeo, `init` also fetches [nuxeo-deployment](https://github.com/aborroy/nuxeo-deployment), and Nuxeo runs in the same stack. Its first `up` builds Nuxeo from source, which takes long. The Nuxeo admin is still `Administrator`/`Administrator`.

After an update of `openarch-app` that pins a newer upstream commit, `up` refuses the setup until it is upgraded. There is no way back, so back up the volumes first:

```sh
openarch app down
openarch app upgrade
openarch app up
```

`upgrade` fetches the new commit and rewrites the build-context URLs in `.env.local`. The secrets stay. The next `up` builds the new images.

It also runs on its own as `openarch-app`.

## Build

```sh
make build        # bin/openarch-app
go test ./...
```

## Community

Questions, ideas and "show what you built" go to the
[Hyland OpenArch group](https://community.hyland.com/group/26-hyland-openarch) on Hyland Community.
Bugs and feature requests for this project go to its GitHub issues.

## License

Apache License 2.0. See [LICENSE](LICENSE).
