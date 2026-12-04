---
title: Local connectors
description: Install a connector on one of the organization's computers so Aphel receives the files dropped in its folders and can read local systems, such as an on-premises ERP database.
sidebar:
  order: 9
---

Some of the organization's data never leaves its own computers: folders where people drop PDFs and XMLs, or the database of an ERP installed on the office server. A **local connector** is a small program installed on that computer. It watches folders and sends their files to Aphel, and it reads the local systems that modules and plugins ask for. It only opens outgoing connections to Aphel, so no port has to be opened on the office network.

The `connectors` module provides this. It needs the `settings.manage` permission.

## Create a connector

1. Open **Integrações › Conectores locais** and select **Novo conector**. Use a name that says where the program runs, such as "Servidor do escritório".
2. Copy the token shown. It appears only once.
3. In the connector program's settings, paste Aphel's address and the token.

When the program connects, the connector shows **Conectado**, with the computer's name, the program version and when it was last seen. A connector that has not been seen for two minutes shows **Desconectado**.

**Novo token** replaces the token: the old one stops working at once, and the program needs the new one. **Excluir** removes the connector, its folders and its file log; files that already came in stay where they were stored.

## Watched folders

Select the folders button of a connector to choose which folders it watches. Each folder has:

| Field | What it does |
| --- | --- |
| Nome | A name for people. |
| Caminho no computador do conector | The folder path on that computer, such as `D:\Documentos`. |
| Destino dos arquivos | The module or plugin that receives the files, for example the [document library](/_aphel/docs/using/document-library/). Only enabled modules and plugins that receive files are offered, each with the file types it accepts. |
| Incluir subpastas | Also watch the folders inside it. |
| Ativa | Turn a folder off without removing it. |

The program only reads the folders: it never moves, renames or deletes a file. It keeps a list of what it already sent (`state\sent-files.redb` next to the program), so it sends only new or changed files, and Aphel answers content it already received with the first result instead of processing it again. A file is sent once it has not changed for a minute, so files still being copied are not sent half-written. Office lock files (`~$…`), `Thumbs.db`, `desktop.ini`, temporary files and the recycle bin are skipped. **Arquivos recebidos** lists the last 100 files and what the destination did with each one: **Aceito**, **Pendente** (waiting for someone to review it), **Recusado** (with the reason) or **Erro**. The log is kept for 180 days.

## Install the program

The program is `aphel-connector.exe`, one file with no other dependency. It needs to reach Aphel over HTTP or HTTPS; it does not accept connections.

1. Copy `aphel-connector.exe` to a folder such as `C:\Aphel\connector`.
2. Right click it and choose **Run as administrator**. With no configuration yet, it asks for Aphel's address and the connector token and writes `aphel-connector.toml` next to the program. It then connects to Aphel, lists each watched folder with how many files it would send and tests each local source, without sending anything.
3. Answer `y` to install it as the Windows service **Aphel connector** (`AphelConnector`), which starts with the computer, restarts after a failure and runs as the local system account. That account must be able to read the watched folders; a network share needs the service to run as a user that can reach it (Services › Aphel connector › Log on).

The program keeps a log in `connector.log` next to it (the previous one in `connector.log.1` after 10 MB). When it is run with no command and something fails, the window stays open with the error until Enter is pressed.

The configuration file looks like this:

```toml
url = "https://aphel.example.com"
token = "apc_…"

[upload]
files_per_minute = 120
scan_minutes = 10

[sources.erp]
kind = "firebird"
host = "127.0.0.1"
port = 3050
database = "D:/Dados/ERP.fdb"
user = "APHEL_LEITURA"
password = "…"
charset = "WIN1252"
```

`url` is Aphel's address and `token` the connector token. `files_per_minute` limits how fast a large folder is sent the first time; `scan_minutes` is how often the folders are checked. Each `[sources.<key>]` connects one local system that a module or plugin declares; the key must match the one shown under **Sistemas locais**. Firebird 2.5 and later are supported, without installing a Firebird client. Restrict the file to administrators, since it holds the token and the database password. After changing it, restart the service.

| Command | What it does |
| --- | --- |
| (none) | The wizard above: writes the configuration when missing, checks it and offers to install the service. |
| `setup` | Asks for the address and the token and writes the configuration file. |
| `check` | Checks the connection, the folders and the local sources without sending anything. |
| `install` | Installs or updates the Windows service and starts it (as administrator). |
| `uninstall` | Stops and removes the Windows service (as administrator). |
| `run` | Runs in the foreground until Ctrl+C. |

Build it from the source with `make connector-windows` (output in `connector/target/x86_64-pc-windows-gnu/release/`).

## Local systems

Modules and plugins can declare a local data source, such as an ERP database, with the queries they need. The connection to each source (path, user, password) is set up in the connector program itself and never comes to Aphel. The program reports which sources it has configured, and only those receive queries.

The program runs only the queries that installed modules and plugins declared; Aphel cannot send it free SQL. Use a read-only database user for these connections.

When a plugin asks for data and no connected connector has the source configured, it receives `connector_offline`. A query that the program does not answer in time fails with `connector_query_timeout`.

## Security

- The token is stored only as a hash. Treat it like a password.
- The program authenticates with `Authorization: Bearer apc_…` and can only use the connector routes: read its configuration, report itself, send files and answer queries.
- Files and query answers are recorded with the connector as the author.
