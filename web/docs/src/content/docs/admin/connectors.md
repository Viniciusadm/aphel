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
| Destino dos arquivos | The module or plugin that receives the files, for example the document library. Only enabled modules and plugins that receive files are offered, each with the file types it accepts. |
| Incluir subpastas | Also watch the folders inside it. |
| Ativa | Turn a folder off without removing it. |

The program sends each new file to its destination and moves it into a `_enviados` subfolder. Sending the same content twice is harmless: Aphel answers with the first result and does not process it again. **Arquivos recebidos** lists the last 100 files and what the destination did with each one: **Aceito**, **Pendente** (waiting for someone to review it), **Recusado** (with the reason) or **Erro**. The log is kept for 180 days.

## Local systems

Modules and plugins can declare a local data source, such as the Dexion ERP database, with the queries they need. The connection to each source (path, user, password) is set up in the connector program itself and never comes to Aphel. The program reports which sources it has configured, and only those receive queries.

The program runs only the queries that installed modules and plugins declared; Aphel cannot send it free SQL. Use a read-only database user for these connections.

When a plugin asks for data and no connected connector has the source configured, it receives `connector_offline`. A query that the program does not answer in time fails with `connector_query_timeout`.

## Security

- The token is stored only as a hash. Treat it like a password.
- The program authenticates with `Authorization: Bearer apc_…` and can only use the connector routes: read its configuration, report itself, send files and answer queries.
- Files and query answers are recorded with the connector as the author.
