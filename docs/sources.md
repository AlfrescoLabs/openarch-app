# Sources for Hyland OpenArch

This page lists every way to bring content into [Hyland OpenArch](https://github.com/hyland/OpenArch)
with the community tools, and how each one keeps the rights of the source. Each user then gets
only the documents they may read, in every search.

> [!IMPORTANT]
> **Not an official Hyland product.** openarch-app, App for OpenArch, the CLI for OpenArch and
> spring-ai-openarch are community projects in the [AlfrescoLabs](https://github.com/AlfrescoLabs)
> organization. Hyland does not officially support them.

Only released builds are in this table. Missing a source? [Request a source](https://github.com/AlfrescoLabs/openarch-app/issues/new?template=request-a-source.yml).

## The sources

| Source | Way in | Who may read | Groups | Changes | Search with | Try it |
| --- | --- | --- | --- | --- | --- | --- |
| Alfresco (bundled, or your own 25.x or later) | App for OpenArch, built-in connector | **Full**: user and group permissions of Alfresco, with folder inheritance | Yes, from Alfresco | Live, from Alfresco events | App for OpenArch | `openarch app init` |
| Nuxeo | App for OpenArch, built-in connector | **Full**: user and group permissions of Nuxeo | Yes, from Nuxeo | Live, from the Nuxeo audit log | App for OpenArch | `openarch app init --alfresco 0 --nuxeo 1` |
| CMIS 1.1 repository | App for OpenArch, CMIS plugin connector | **Users only**: user grants and everyone from the CMIS permissions | No: group grants give no access | Run `openarch app sync` | App for OpenArch | `openarch app init --cmis-env cmis.env` |
| Folder on this machine | App for OpenArch, file share plugin connector | **Set by hand**: `--filesystem-reader` names who may read the whole folder | No | Run `openarch app sync` | App for OpenArch | `openarch app init --filesystem <folder>` |
| Your own documents (JSON load plans) | CLI for OpenArch, `openarch load` (0.12.0 or later) | **Set in Hyland OpenArch**: the access list of the folder each document goes to | Yes, Hyland OpenArch groups | Run `openarch load` again; it skips what is already stored | CLI for OpenArch | [examples/load](https://github.com/AlfrescoLabs/openarch-cli/tree/main/examples/load) |
| Your Spring AI application | [spring-ai-openarch](https://github.com/AlfrescoLabs/spring-ai-openarch), `VectorStore.add` (0.1.0 or later) | **From your app**: the readers your app names for each document, plus the folder grants | Yes, Hyland OpenArch groups | Your app adds, replaces and deletes documents | Spring AI, CLI for OpenArch | [spring-ai-openarch README](https://github.com/AlfrescoLabs/spring-ai-openarch#readers) |

What the "Who may read" values mean:

- **Full**: user grants, group grants and folder inheritance of the source decide who gets a document.
- **Users only**: user grants decide. A group grant gives no access, so nothing leaks, but group
  members miss those documents.
- **Set by hand**: you name the readers when you set up the source. The source's own permissions
  are not read.
- **Set in Hyland OpenArch**: the documents get the access lists of Hyland OpenArch, with its own
  users and groups.
- **From your app**: your application names the readers when it writes each document.

One setup of App for OpenArch can have several folders, each with its own readers, and one CMIS
repository: see [more connector sources](../README.md#more-connector-sources) in the README.

## Two ways to search

- **App for OpenArch** (the first four rows): a person logs in with a source login, for example to
  Alfresco. The RAG service of App for OpenArch then uses the same user name for every source of
  the setup, and asks Alfresco and Nuxeo for that user's groups. Search with its REST API, its MCP
  server, or the sample UI. Install it with [openarch-app](../README.md).
- **CLI for OpenArch** (the last two rows): users are Hyland OpenArch users, and Hyland OpenArch
  itself filters every search (administrators see every document). Search with `openarch query`, `openarch mcp`, or Spring AI.

The two ways do not mix in one answer: content of the first four rows is searched through App for
OpenArch, and content of the last two through Hyland OpenArch users.

## Request a source

Open a [source request](https://github.com/AlfrescoLabs/openarch-app/issues/new?template=request-a-source.yml).
Say which system, how it stores who may read a document, and whether it can run on a laptop with
test data. Questions go to the [Hyland OpenArch group](https://community.hyland.com/group/26-hyland-openarch)
on Hyland Community.
