export interface paths {
    "/api/v1/connectors": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["connectors_list"];
        put?: never;
        post: operations["connectors_create"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connectors/agent/config": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["connectors_agent_config"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connectors/agent/files": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["connectors_agent_file"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connectors/agent/files/{file_id}/filing": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["connectors_agent_filing"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connectors/agent/heartbeat": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["connectors_agent_heartbeat"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connectors/agent/requests": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["connectors_agent_next_request"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connectors/agent/requests/{request_id}/result": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["connectors_agent_result"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connectors/intakes": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["connectors_intakes"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connectors/sources": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["connectors_sources"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connectors/{connector_id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["connectors_get"];
        put?: never;
        post?: never;
        delete: operations["connectors_delete"];
        options?: never;
        head?: never;
        patch: operations["connectors_rename"];
        trace?: never;
    };
    "/api/v1/connectors/{connector_id}/files": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["connectors_files"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connectors/{connector_id}/folders": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put: operations["connectors_save_folders"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/connectors/{connector_id}/token": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["connectors_rotate_token"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
}
export type webhooks = Record<string, never>;
export interface components {
    schemas: {
        SourceResponse: {
            /** @example erp */
            key: string;
            /** @example firebird */
            kind: string;
            /** @example ERP */
            label: string;
            queries: string[];
        };
        IntakeResponse: {
            /**
             * @example [
             *       "pdf"
             *     ]
             */
            extensions: string[];
            /** @example document_library.documents */
            key: string;
            /** @example Biblioteca de documentos */
            label: string;
            source?: string | null;
        };
        ReceivedFileResponse: {
            checksum: string;
            file_id?: string | null;
            filing_message?: string | null;
            filing_path?: string | null;
            /** @example moved */
            filing_status?: string | null;
            folder_id?: string | null;
            id: string;
            message?: string | null;
            move_to?: null | components["schemas"]["MoveInstruction"];
            /** Format: date-time */
            received_at: string;
            record_id?: string | null;
            record_type?: string | null;
            /** @example 2026/contrato.pdf */
            relative_path: string;
            /** Format: int64 */
            size: number;
            /** @example accepted */
            status: string;
        };
        MoveInstruction: {
            /** @example D:\Clientes\12345678000190\CND Federal 2026-11.pdf */
            path: string;
            /** @example D:\Clientes */
            root: string;
        };
        FolderRequest: {
            enabled?: boolean;
            filing?: null | components["schemas"]["FolderFiling"];
            id?: string | null;
            include_subfolders?: boolean;
            intake: string;
            name: string;
            path: string;
        };
        FolderFiling: {
            /** @example {owner.tax_id|digits}\{name} */
            accepted?: string | null;
            /** @example D:\Clientes */
            root: string;
            /** @example Nao reconhecidos\{year}-{month}\{original} */
            unaccepted?: string | null;
        };
        FolderResponse: {
            enabled: boolean;
            filing?: null | components["schemas"]["FolderFiling"];
            id: string;
            include_subfolders: boolean;
            /** @example document_library.documents */
            intake: string;
            /** @example Documentos dos clientes */
            name: string;
            /** @example D:\Documentos */
            path: string;
        };
        ConnectorWithToken: {
            connector: components["schemas"]["ConnectorResponse"];
            /** @example apc_1a2b3c4d… */
            token: string;
        };
        ConnectorResponse: {
            agent_host?: string | null;
            agent_version?: string | null;
            /** Format: date-time */
            created_at: string;
            folders: components["schemas"]["FolderResponse"][];
            id: string;
            /** Format: date-time */
            last_seen_at?: string | null;
            /** @example Servidor de arquivos */
            name: string;
            online: boolean;
            /**
             * @example [
             *       "erp"
             *     ]
             */
            sources: string[];
            /** @example apc_1a2b3c4d */
            token_prefix: string;
        };
        Data_Vec_FolderResponse: {
            data: {
                enabled: boolean;
                filing?: null | components["schemas"]["FolderFiling"];
                id: string;
                include_subfolders: boolean;
                /** @example document_library.documents */
                intake: string;
                /** @example Documentos dos clientes */
                name: string;
                /** @example D:\Documentos */
                path: string;
            }[];
        };
        FoldersRequest: {
            folders: components["schemas"]["FolderRequest"][];
        };
        Data_Vec_ReceivedFileResponse: {
            data: {
                checksum: string;
                file_id?: string | null;
                filing_message?: string | null;
                filing_path?: string | null;
                /** @example moved */
                filing_status?: string | null;
                folder_id?: string | null;
                id: string;
                message?: string | null;
                move_to?: null | components["schemas"]["MoveInstruction"];
                /** Format: date-time */
                received_at: string;
                record_id?: string | null;
                record_type?: string | null;
                /** @example 2026/contrato.pdf */
                relative_path: string;
                /** Format: int64 */
                size: number;
                /** @example accepted */
                status: string;
            }[];
        };
        Data_ConnectorResponse: {
            data: {
                agent_host?: string | null;
                agent_version?: string | null;
                /** Format: date-time */
                created_at: string;
                folders: components["schemas"]["FolderResponse"][];
                id: string;
                /** Format: date-time */
                last_seen_at?: string | null;
                /** @example Servidor de arquivos */
                name: string;
                online: boolean;
                /**
                 * @example [
                 *       "erp"
                 *     ]
                 */
                sources: string[];
                /** @example apc_1a2b3c4d */
                token_prefix: string;
            };
        };
        Data_Vec_SourceResponse: {
            data: {
                /** @example erp */
                key: string;
                /** @example firebird */
                kind: string;
                /** @example ERP */
                label: string;
                queries: string[];
            }[];
        };
        Data_Vec_IntakeResponse: {
            data: {
                /**
                 * @example [
                 *       "pdf"
                 *     ]
                 */
                extensions: string[];
                /** @example document_library.documents */
                key: string;
                /** @example Biblioteca de documentos */
                label: string;
                source?: string | null;
            }[];
        };
        AgentResultRequest: {
            error?: string | null;
            rows?: Record<string, never>[] | null;
        };
        Data_AgentRequestResponse: {
            data: {
                id: string;
                params: Record<string, never>;
                /** @example companies */
                query: string;
                /** @example erp */
                source: string;
                statement: string;
            };
        };
        AgentRequestResponse: {
            id: string;
            params: Record<string, never>;
            /** @example companies */
            query: string;
            /** @example erp */
            source: string;
            statement: string;
        };
        HeartbeatRequest: {
            /** @example CAC-GFIN-ASSINA */
            host?: string | null;
            /**
             * @example [
             *       "erp"
             *     ]
             */
            sources?: string[];
            /** @example 0.1.0 */
            version?: string | null;
        };
        FilingReportRequest: {
            error?: string | null;
            /** @example D:\Clientes\12345678000190\CND Federal 2026-11 (2).pdf */
            path?: string | null;
        };
        Data_ReceivedFileResponse: {
            data: {
                checksum: string;
                file_id?: string | null;
                filing_message?: string | null;
                filing_path?: string | null;
                /** @example moved */
                filing_status?: string | null;
                folder_id?: string | null;
                id: string;
                message?: string | null;
                move_to?: null | components["schemas"]["MoveInstruction"];
                /** Format: date-time */
                received_at: string;
                record_id?: string | null;
                record_type?: string | null;
                /** @example 2026/contrato.pdf */
                relative_path: string;
                /** Format: int64 */
                size: number;
                /** @example accepted */
                status: string;
            };
        };
        Data_AgentConfigResponse: {
            data: {
                connector_id: string;
                folders: components["schemas"]["AgentFolder"][];
                name: string;
                /** Format: int32 */
                poll_seconds: number;
                sources: components["schemas"]["AgentSource"][];
            };
        };
        AgentSource: {
            key: string;
            kind: string;
            queries: components["schemas"]["AgentQuery"][];
        };
        AgentQuery: {
            key: string;
            params: string[];
            statement: string;
        };
        AgentFolder: {
            /**
             * @example [
             *       "pdf",
             *       "xml"
             *     ]
             */
            extensions: string[];
            id: string;
            include_subfolders: boolean;
            path: string;
        };
        AgentConfigResponse: {
            connector_id: string;
            folders: components["schemas"]["AgentFolder"][];
            name: string;
            /** Format: int32 */
            poll_seconds: number;
            sources: components["schemas"]["AgentSource"][];
        };
        Data_ConnectorWithToken: {
            data: {
                connector: components["schemas"]["ConnectorResponse"];
                /** @example apc_1a2b3c4d… */
                token: string;
            };
        };
        ConnectorRequest: {
            /** @example Servidor de arquivos */
            name: string;
        };
        ErrorEnvelope: {
            error: components["schemas"]["ErrorBody"];
        };
        ErrorBody: {
            /** @example validation_error */
            code: string;
            details?: Record<string, never> | null;
            message: string;
        };
        Data_Vec_ConnectorResponse: {
            data: {
                agent_host?: string | null;
                agent_version?: string | null;
                /** Format: date-time */
                created_at: string;
                folders: components["schemas"]["FolderResponse"][];
                id: string;
                /** Format: date-time */
                last_seen_at?: string | null;
                /** @example Servidor de arquivos */
                name: string;
                online: boolean;
                /**
                 * @example [
                 *       "erp"
                 *     ]
                 */
                sources: string[];
                /** @example apc_1a2b3c4d */
                token_prefix: string;
            }[];
        };
    };
    responses: never;
    parameters: never;
    requestBodies: never;
    headers: never;
    pathItems: never;
}
export type $defs = Record<string, never>;
export interface operations {
    connectors_list: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Local connectors with their folders, whether the agent is online (seen in the last 2 minutes), the sources it reported as configured and its version. Needs `settings.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_ConnectorResponse"];
                };
            };
            /** @description Missing `settings.manage` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description API token rate limit exceeded (`rate_limited`); see `Retry-After` and `X-RateLimit-*` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_create: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ConnectorRequest"];
            };
        };
        responses: {
            /** @description Connector created (`connector.created`). The token is shown only now: paste it into the agent's configuration */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_ConnectorWithToken"];
                };
            };
            /** @description Missing `settings.manage` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Another connector has this name (`connector_name_taken`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Invalid name (`connector_invalid`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
            422: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description API token rate limit exceeded (`rate_limited`); see `Retry-After` and `X-RateLimit-*` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_agent_config: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description For the agent: its folders (path, subfolders, accepted extensions) and the declared sources with their queries. Authenticated with the connector token as `Authorization: Bearer apc_…` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AgentConfigResponse"];
                };
            };
            /** @description Missing or invalid connector token, sent as `Authorization: Bearer apc_…` (`connector_invalid_token`) */
            401: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_agent_file: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path?: never;
            cookie?: never;
        };
        /** @description Fields `folder_id`, `relative_path` and `file` */
        requestBody?: {
            content: {
                "multipart/form-data": unknown;
            };
        };
        responses: {
            /** @description What the folder's intake did with the file (`accepted`, `pending`, `rejected` or `error`, with a message). Sending the same content again answers the first result without processing it twice, so the agent can retry safely. When the folder files what it reads, `move_to` carries the destination Aphel resolved; the agent moves the file there (inside `move_to.root`, never overwriting) and reports with `POST /connectors/agent/files/{file_id}/filing` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_ReceivedFileResponse"];
                };
            };
            /** @description Missing or invalid connector token, sent as `Authorization: Bearer apc_…` (`connector_invalid_token`) */
            401: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The folder is not watched by this connector (`connector_folder_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The file is larger than the upload limit (`file_too_large`) */
            413: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Missing form fields (`validation_error`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
            422: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_agent_filing: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                file_id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["FilingReportRequest"];
            };
        };
        responses: {
            /** @description The agent reports where it moved a received file (`path`, which may carry a suffix when the name was taken) or why it could not (`error`) */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Missing or invalid connector token, sent as `Authorization: Bearer apc_…` (`connector_invalid_token`) */
            401: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The file was not received from this connector (`connector_file_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Neither `path` nor `error` was sent (`validation_error`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
            422: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_agent_heartbeat: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["HeartbeatRequest"];
            };
        };
        responses: {
            /** @description The agent reports its version, computer name and the declared sources it has configured; only those sources get queries */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Missing or invalid connector token, sent as `Authorization: Bearer apc_…` (`connector_invalid_token`) */
            401: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
            422: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_agent_next_request: {
        parameters: {
            query?: {
                /** @example 25 */
                wait?: number | null;
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description The next query to run on one of the sources this agent has configured, already reserved for it. `wait` (up to 25 seconds) keeps the request open until one arrives */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AgentRequestResponse"];
                };
            };
            /** @description Nothing to run; ask again */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Missing or invalid connector token, sent as `Authorization: Bearer apc_…` (`connector_invalid_token`) */
            401: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_agent_result: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                request_id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["AgentResultRequest"];
            };
        };
        responses: {
            /** @description Answer to a reserved query: the rows (up to 10,000 are kept) or the error the source gave */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Missing or invalid connector token, sent as `Authorization: Bearer apc_…` (`connector_invalid_token`) */
            401: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The query is not reserved for this agent or was already answered or expired (`connector_request_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
            422: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_intakes: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Where a watched folder can send its files: the intakes that enabled modules and plugins contribute to `connectors.intake`, with the file extensions each accepts. Needs `settings.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_IntakeResponse"];
                };
            };
            /** @description Missing `settings.manage` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description API token rate limit exceeded (`rate_limited`); see `Retry-After` and `X-RateLimit-*` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_sources: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Local data sources that enabled modules and plugins declare in `connectors.source` (for example a local ERP database), with their query names. The agent connects to them with settings kept on its own computer. Needs `settings.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_SourceResponse"];
                };
            };
            /** @description Missing `settings.manage` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description API token rate limit exceeded (`rate_limited`); see `Retry-After` and `X-RateLimit-*` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_get: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                connector_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description The connector and its folders. Needs `settings.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_ConnectorResponse"];
                };
            };
            /** @description Connector not found (`connector_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description API token rate limit exceeded (`rate_limited`); see `Retry-After` and `X-RateLimit-*` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_delete: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                connector_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Connector deleted (`connector.deleted`); its token stops working and its file log and pending requests go away */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Connector not found (`connector_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description API token rate limit exceeded (`rate_limited`); see `Retry-After` and `X-RateLimit-*` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_rename: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                connector_id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ConnectorRequest"];
            };
        };
        responses: {
            /** @description Connector renamed (`connector.updated`) */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_ConnectorResponse"];
                };
            };
            /** @description Connector not found (`connector_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Another connector has this name (`connector_name_taken`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description API token rate limit exceeded (`rate_limited`); see `Retry-After` and `X-RateLimit-*` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_files: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                connector_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description The last 100 files the agent sent, newest first, with what the intake did (`accepted`, `pending`, `rejected` or `error`) and its message. Kept for 180 days */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_ReceivedFileResponse"];
                };
            };
            /** @description Connector not found (`connector_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description API token rate limit exceeded (`rate_limited`); see `Retry-After` and `X-RateLimit-*` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_save_folders: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                connector_id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["FoldersRequest"];
            };
        };
        responses: {
            /** @description Watched folders replaced (`connector.updated`). Each folder is a path on the agent's computer and the intake that receives its files. The agent picks the change up on its next configuration refresh */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_FolderResponse"];
                };
            };
            /** @description Connector not found (`connector_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Invalid name, path or intake, a repeated path or more than 50 folders (`connector_invalid`) */
            422: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description API token rate limit exceeded (`rate_limited`); see `Retry-After` and `X-RateLimit-*` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    connectors_rotate_token: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                connector_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description New token (`connector.token_rotated`), shown only now; the old one stops working at once */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_ConnectorWithToken"];
                };
            };
            /** @description Connector not found (`connector_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
            422: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description API token rate limit exceeded (`rate_limited`); see `Retry-After` and `X-RateLimit-*` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
}
