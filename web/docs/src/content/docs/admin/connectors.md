---
title: Local connectors
description: Install a connector on one of the organization's computers so Aphel receives the files dropped in its folders and can read local systems, such as an on-premises ERP database.
sidebar:
  order: 9
---

Some of the organization's data never leaves its own computers: folders where people drop PDFs and XMLs, or the database of an ERP installed on the office server. A **local connector** is a small program installed on that computer. It watches folders and sends their files to Aphel, and it reads the local systems that modules and plugins ask for. It only opens outgoing connections to Aphel, so no port has to be opened on the office network.

The `connectors` module provides this. It needs the `settings.manage` permission.

## Create a connector

1. Open **Integrações › Conectores locais** and select **Novo conector**. Use a name that says where the program runs, such as "Servidor de arquivos".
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
| Mover os arquivos depois que o Aphel os receber | Optional; see [Filing what was read](#filing-what-was-read). |

Unless a folder is set to file what it reads, the program only reads it: it never moves, renames or deletes a file. It keeps a list of what it already sent (`state\sent-files.redb` next to its configuration), so it sends only new or changed files, and Aphel answers content it already received with the first result instead of processing it again. A file is sent once it has not changed for a minute, so files still being copied are not sent half-written. Office lock files (`~$…`), `Thumbs.db`, `desktop.ini`, temporary files and the recycle bin are skipped. **Arquivos recebidos** lists the last 100 files and what the destination did with each one: **Aceito**, **Pendente** (waiting for someone to review it), **Recusado** (with the reason) or **Erro**. The log is kept for 180 days.

## Filing what was read

Staff who still browse the shared folders can have the connector tidy them: once Aphel has received a file, the program moves it out of the watched folder to a path Aphel chooses from what it stored, such as one folder per client named by its tax ID. This is off by default. Turn on **Mover os arquivos depois que o Aphel os receber** in the folder and fill in:

| Field | What it does |
| --- | --- |
| Pasta de destino | The full path of the folder the files are moved into, on the connector's computer, such as `D:\Clientes`. It must exist; the program creates the folders inside it. It must be outside the watched folder when subfolders are included, or the program would read the moved files again. |
| Caminho dos arquivos aceitos | Where accepted files go, inside the destination folder. Empty keeps them where they are. |
| Caminho dos arquivos pendentes ou recusados | Where files the destination left pending or rejected go. Empty keeps them where they are. |

Paths use `\` between folders and these placeholders, resolved by Aphel for each file:

| Placeholder | Value |
| --- | --- |
| `{name}` | The name the destination gave the file, such as the document name in the document library; the original name when it gives none. The original extension is kept. |
| `{original}` | The file name in the watched folder. |
| `{extension}` | Its extension, in lower case. |
| `{year}`, `{month}`, `{day}` | The date the destination gives the file (the document period or issue date in the document library), or the day it was received. |
| `{owner.<field>}` | A field of the record the file belongs to, such as `{owner.tax_id}` or `{owner.name}` for the client a document was filed under. |
| `{<key>}` | Any other value the destination provides (the document library gives `{identifier}`). |

Add `|digits`, `|upper` or `|lower` to change a value: `{owner.tax_id|digits}` keeps only the digits of a formatted tax ID. Characters that cannot be in a Windows file name become `-`. For example, with the destination folder `D:\Clientes`:

```text
Aceitos:               {owner.tax_id|digits}\{name}
Pendentes ou recusados: _Revisar\{year}-{month}\{original}
```

Aphel decides every destination; the program never builds paths from a file's content. It moves a file only when Aphel answers with a destination inside the folder's destination folder, never over another file (a taken name gets ` (2)`, ` (3)`, …), and reports where the file went. Files whose destination ended in **Erro** stay where they are. When a placeholder has no value (for example, the client has no tax ID), the file stays and **Arquivos recebidos** shows why; it shows **Movido para …** for moved files and **Não movido** with the reason otherwise. A move that fails for a passing reason, such as a file still open, is tried again on the next check; a destination folder that does not exist is not retried until the file changes. In the program window, **Envios recentes** shows **Movido** or **Não movido**.

The service account needs permission to change the watched folder and the destination folder. Older programs ignore the destination and keep only reading.

Modules and plugins that receive files can fill these values: the intake answer (`connectors.intake`) may carry `filing` with `name`, `owner_type` and `owner_id` (the record the file belongs to), `date` (`YYYY-MM-DD`) and `values` (a map of extra placeholders).

## Install the program

The program is `aphel-connector.exe`, one file with no other dependency. It needs to reach Aphel over HTTP or HTTPS; it does not accept connections.

1. Open `aphel-connector.exe` from anywhere, such as the Downloads folder. With no configuration yet, it asks for Aphel's address and the connector token, then connects to Aphel, lists each watched folder with how many files it would send and tests each local source, without sending anything.
2. Answer `y` to install it. Windows asks for administrator rights; the program copies itself to `C:\Program Files\Aphel\Connector`, keeps its configuration, log and state in `C:\ProgramData\Aphel\Connector` and installs the Windows service **Aphel connector** (`AphelConnector`), which starts with the computer, restarts after a failure and runs as the local system account. That account must be able to read the watched folders; a network share needs the service to run as a user that can reach it (Services › Aphel connector › Log on).
3. The **Aphel Connector** window opens. Opening the program again, once the service is installed, opens this window.

| Tab | What it has |
| --- | --- |
| Conexão | Aphel's address and the token (**Salvar e reiniciar** keeps the rest of the configuration, such as the local sources, and restarts the service), the service state with **Iniciar**, **Parar** and **Reiniciar**, and links to the configuration folder and the log. Changes ask Windows for administrator rights. |
| Envios recentes | The last 500 files sent and what Aphel did with each one (**Aceito**, **Pendente**, **Recusado**, **Erro**), refreshed every few seconds. |
| Diagnóstico | Runs the check of step 1 again and shows its result. |

The log is `connector.log` in the configuration folder (the previous one in `connector.log.1` after 10 MB). A connector installed before, with `aphel-connector.toml` next to the program, keeps using that file until it is installed again, which moves the configuration and the list of files already sent to ProgramData.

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
| (none) | The steps above, or the window once the service is installed. |
| `panel` | Opens the window. |
| `setup [--url … --token …] [--restart]` | Writes the address and the token, asking for them when not given, and keeps the rest of the file. |
| `check` | Checks the connection, the folders and the local sources without sending anything. |
| `status [--json]` | Shows the configuration and the service state. |
| `history [--json] [--limit n]` | Shows the last files sent. |
| `install` | Installs or updates the program and the Windows service and starts it (as administrator). |
| `start`, `stop`, `restart` | Control the Windows service (as administrator). |
| `uninstall` | Stops and removes the Windows service (as administrator). |
| `run` | Runs in the foreground until Ctrl+C. |
| `--config <file>` | Uses another configuration file with any command. |

Build it from the source with `make connector-windows` (output in `connector/target/x86_64-pc-windows-gnu/release/`).

## Local systems

Modules and plugins can declare a local data source, such as an ERP database, with the queries they need. The connection to each source (path, user, password) is set up in the connector program itself and never comes to Aphel. The program reports which sources it has configured, and only those receive queries.

The program runs only the queries that installed modules and plugins declared; Aphel cannot send it free SQL. Use a read-only database user for these connections.

When a plugin asks for data and no connected connector has the source configured, it receives `connector_offline`. A query that the program does not answer in time fails with `connector_query_timeout`.

## Security

- The token is stored only as a hash. Treat it like a password.
- The program authenticates with `Authorization: Bearer apc_…` and can only use the connector routes: read its configuration, report itself, send files, report where it moved them and answer queries.
- The program moves a file only inside the destination folder set for its folder, and refuses paths with `..` or that point back into the watched folder.
- Files and query answers are recorded with the connector as the author.
