export interface paths {
    "/api/v1/document-library/documents": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["document_library_upload"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/documents/{document_id}/file": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["document_library_file"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/downloads": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["document_library_downloads"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/inbox": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["document_library_inbox"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/inbox/count": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["document_library_inbox_count"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/inbox/reprocess": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["document_library_reprocess"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/inbox/{item_id}/discard": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["document_library_discard"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/inbox/{item_id}/file": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["document_library_inbox_file"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/inbox/{item_id}/resolve": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["document_library_resolve"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/inbox/{item_id}/text": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["document_library_inbox_text"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/matrix": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["document_library_matrix"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/owner-rules": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["document_library_owner_rules"];
        put: operations["document_library_save_owner_rules"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/records/{record_type}/{record_id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["document_library_record"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/types": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["document_library_types"];
        put?: never;
        post: operations["document_library_create_type"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/types/test": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["document_library_test_type"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/document-library/types/{type_id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put: operations["document_library_update_type"];
        post?: never;
        delete: operations["document_library_delete_type"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
}
export type webhooks = Record<string, never>;
export interface components {
    schemas: {
        DocumentDownload: {
            customer_name?: string | null;
            document_id: string;
            downloaded_at: string;
            file_name: string;
            id: string;
            ip?: string | null;
            record_id: string;
            record_title?: string | null;
            record_type: string;
            user_id?: string | null;
        };
        DocumentReprocessed: {
            /** Format: int64 */
            pending: number;
            /** Format: int64 */
            stored: number;
        };
        DocumentInboxText: {
            text?: string | null;
        };
        DocumentMatrixRow: {
            cells: components["schemas"]["DocumentMatrixCell"][];
            record_id: string;
            title: string;
        };
        DocumentMatrixCell: {
            document_id?: string | null;
            document_type_id: string;
            /** Format: date */
            expires_on?: string | null;
            /** @example due_15 */
            situation: string;
        };
        DocumentMetadataRequest: {
            /** Format: date */
            expires_on?: string | null;
            identifier?: string | null;
            /** Format: date */
            issued_on?: string | null;
            /**
             * Format: date
             * @example 2026-08-01
             */
            period?: string | null;
            /** Format: int32 */
            year?: number | null;
        };
        DocumentTestResponse: {
            detected: Record<string, never>;
            document_type_id?: string | null;
            document_type_name?: string | null;
            file_name?: string | null;
            identifiers: string[];
            /** @example text */
            matched_by?: string | null;
            owner?: null | components["schemas"]["DocumentOwner"];
            rules_match?: boolean | null;
            text_excerpt?: string | null;
        };
        DocumentOwner: {
            record_id: string;
            record_type: string;
            title?: string | null;
        };
        DocumentUploadResponse: {
            document?: null | components["schemas"]["LibraryDocumentResponse"];
            /** @example stored */
            outcome: string;
            pending?: null | components["schemas"]["DocumentInboxItemResponse"];
        };
        DocumentInboxItemResponse: {
            /** Format: date-time */
            created_at: string;
            detail?: string | null;
            detected: Record<string, never>;
            document_type_id?: string | null;
            existing_document_id?: string | null;
            file_name: string;
            found_identifier?: string | null;
            id: string;
            owner?: null | components["schemas"]["DocumentOwner"];
            /** @example owner_not_found */
            reason: string;
            /** @example connector */
            source: string;
            source_detail?: string | null;
        };
        LibraryDocumentResponse: {
            /** Format: date-time */
            created_at: string;
            document_type_id: string;
            /** Format: date */
            expires_on?: string | null;
            id: string;
            identifier?: string | null;
            /** Format: date */
            issued_on?: string | null;
            name: string;
            notes?: string | null;
            /** Format: date */
            period?: string | null;
            record_id: string;
            record_type: string;
            replaced_by?: string | null;
            /** Format: int64 */
            size: number;
            /** @example connector */
            source: string;
            source_detail?: string | null;
            /** @example valid */
            status: string;
        };
        DocumentOwnerRule: {
            /** @example client_code */
            field: string;
            /** @example (?:^|/)[^/]* - (?<value>\d+)(?:/|$) */
            pattern: string;
            /** @example organizations.organization */
            record_type: string;
        };
        LibraryRecordDocumentsResponse: {
            documents: components["schemas"]["LibraryDocumentResponse"][];
            types: components["schemas"]["DocumentTypeResponse"][];
        };
        DocumentTypeResponse: {
            extraction: components["schemas"]["DocumentExtraction"];
            group_name: string;
            id: string;
            is_active: boolean;
            is_expected: boolean;
            key: string;
            name: string;
            name_pattern: string;
            owner_by_root: boolean;
            portal_roles: string[];
            /** Format: int32 */
            position: number;
            record_types: string[];
            request_assignee_field?: string | null;
            request_service?: string | null;
            rules: components["schemas"]["DocumentRule"][];
            tracking_field?: string | null;
            validity: string;
            /** Format: int32 */
            validity_days?: number | null;
            versioning: string;
            /** Format: int32 */
            warn_days: number;
        };
        DocumentRule: {
            /** Format: int32 */
            line?: number | null;
            required?: boolean;
            scope: components["schemas"]["DocumentRuleScope"];
            text: string;
        };
        /** @enum {string} */
        DocumentRuleScope: "header" | "line" | "anywhere";
        DocumentExtraction: {
            expires?: string[];
            identifier?: string[];
            issued?: string[];
            period?: string[];
            year?: string[];
        };
        Data_DocumentTestResponse: {
            data: {
                detected: Record<string, never>;
                document_type_id?: string | null;
                document_type_name?: string | null;
                file_name?: string | null;
                identifiers: string[];
                /** @example text */
                matched_by?: string | null;
                owner?: null | components["schemas"]["DocumentOwner"];
                rules_match?: boolean | null;
                text_excerpt?: string | null;
            };
        };
        Data_DocumentTypeResponse: {
            data: {
                extraction: components["schemas"]["DocumentExtraction"];
                group_name: string;
                id: string;
                is_active: boolean;
                is_expected: boolean;
                key: string;
                name: string;
                name_pattern: string;
                owner_by_root: boolean;
                portal_roles: string[];
                /** Format: int32 */
                position: number;
                record_types: string[];
                request_assignee_field?: string | null;
                request_service?: string | null;
                rules: components["schemas"]["DocumentRule"][];
                tracking_field?: string | null;
                validity: string;
                /** Format: int32 */
                validity_days?: number | null;
                versioning: string;
                /** Format: int32 */
                warn_days: number;
            };
        };
        DocumentTypeRequest: {
            extraction?: components["schemas"]["DocumentExtraction"];
            /** @example Certidões */
            group_name: string;
            is_active?: boolean;
            is_expected?: boolean;
            /** @example cnd */
            key: string;
            /** @example CND - Receita Federal */
            name: string;
            /** @example Cert_CND_{DDMMAA}.pdf */
            name_pattern: string;
            owner_by_root?: boolean;
            portal_roles?: string[];
            /** Format: int32 */
            position?: number;
            /**
             * @example [
             *       "organizations.organization"
             *     ]
             */
            record_types: string[];
            /** @example account_manager */
            request_assignee_field?: string | null;
            request_service?: string | null;
            rules?: components["schemas"]["DocumentRule"][];
            /** @example tracked_documents */
            tracking_field?: string | null;
            /** @example from_document */
            validity: string;
            /** Format: int32 */
            validity_days?: number | null;
            /** @example replace */
            versioning: string;
            /** Format: int32 */
            warn_days?: number;
        };
        Data_Vec_DocumentTypeResponse: {
            data: {
                extraction: components["schemas"]["DocumentExtraction"];
                group_name: string;
                id: string;
                is_active: boolean;
                is_expected: boolean;
                key: string;
                name: string;
                name_pattern: string;
                owner_by_root: boolean;
                portal_roles: string[];
                /** Format: int32 */
                position: number;
                record_types: string[];
                request_assignee_field?: string | null;
                request_service?: string | null;
                rules: components["schemas"]["DocumentRule"][];
                tracking_field?: string | null;
                validity: string;
                /** Format: int32 */
                validity_days?: number | null;
                versioning: string;
                /** Format: int32 */
                warn_days: number;
            }[];
        };
        Data_LibraryRecordDocumentsResponse: {
            data: {
                documents: components["schemas"]["LibraryDocumentResponse"][];
                types: components["schemas"]["DocumentTypeResponse"][];
            };
        };
        DocumentOwnerRulesRequest: {
            rules: components["schemas"]["DocumentOwnerRule"][];
        };
        Data_Vec_DocumentOwnerRule: {
            data: {
                /** @example client_code */
                field: string;
                /** @example (?:^|/)[^/]* - (?<value>\d+)(?:/|$) */
                pattern: string;
                /** @example organizations.organization */
                record_type: string;
            }[];
        };
        Page_DocumentMatrixRow: {
            data: {
                cells: components["schemas"]["DocumentMatrixCell"][];
                record_id: string;
                title: string;
            }[];
            meta: components["schemas"]["PageMeta"];
        };
        /**
         * @example {
         *       "page": 1,
         *       "per_page": 25,
         *       "total": 120
         *     }
         */
        PageMeta: {
            /** Format: int32 */
            page: number;
            /** Format: int32 */
            per_page: number;
            /** Format: int64 */
            total: number;
        };
        Data_DocumentInboxText: {
            data: {
                text?: string | null;
            };
        };
        Data_LibraryDocumentResponse: {
            data: {
                /** Format: date-time */
                created_at: string;
                document_type_id: string;
                /** Format: date */
                expires_on?: string | null;
                id: string;
                identifier?: string | null;
                /** Format: date */
                issued_on?: string | null;
                name: string;
                notes?: string | null;
                /** Format: date */
                period?: string | null;
                record_id: string;
                record_type: string;
                replaced_by?: string | null;
                /** Format: int64 */
                size: number;
                /** @example connector */
                source: string;
                source_detail?: string | null;
                /** @example valid */
                status: string;
            };
        };
        DocumentResolveRequest: {
            document_type_id: string;
            metadata?: components["schemas"]["DocumentMetadataRequest"];
            record_id: string;
            /** @example organizations.organization */
            record_type: string;
        };
        Data_DocumentReprocessed: {
            data: {
                /** Format: int64 */
                pending: number;
                /** Format: int64 */
                stored: number;
            };
        };
        Data_DocumentInboxCountResponse: {
            data: {
                /** Format: int64 */
                open: number;
            };
        };
        DocumentInboxCountResponse: {
            /** Format: int64 */
            open: number;
        };
        Data_Vec_DocumentInboxItemResponse: {
            data: {
                /** Format: date-time */
                created_at: string;
                detail?: string | null;
                detected: Record<string, never>;
                document_type_id?: string | null;
                existing_document_id?: string | null;
                file_name: string;
                found_identifier?: string | null;
                id: string;
                owner?: null | components["schemas"]["DocumentOwner"];
                /** @example owner_not_found */
                reason: string;
                /** @example connector */
                source: string;
                source_detail?: string | null;
            }[];
        };
        Page_DocumentDownload: {
            data: {
                customer_name?: string | null;
                document_id: string;
                downloaded_at: string;
                file_name: string;
                id: string;
                ip?: string | null;
                record_id: string;
                record_title?: string | null;
                record_type: string;
                user_id?: string | null;
            }[];
            meta: components["schemas"]["PageMeta"];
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
        Data_DocumentUploadResponse: {
            data: {
                document?: null | components["schemas"]["LibraryDocumentResponse"];
                /** @example stored */
                outcome: string;
                pending?: null | components["schemas"]["DocumentInboxItemResponse"];
            };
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
    document_library_upload: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path?: never;
            cookie?: never;
        };
        /** @description Field `file`; optional `record_type` and `record_id` (the owner), `document_type_id` and `metadata` (JSON with `issued_on`, `expires_on`, `period`, `year`, `identifier`). What is left out is recognized from the file */
        requestBody?: {
            content: {
                "multipart/form-data": unknown;
            };
        };
        responses: {
            /** @description `stored` (`document.created`), `already_stored` (same content already kept) or `pending` (waiting in the inbox, with the reason). Needs `document_library.upload` and, with an owner, edit access to it */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_DocumentUploadResponse"];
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
            /** @description Missing file, unsupported file type, a type not kept for the record or missing information (`validation_error`, `file_type_not_allowed`, `empty_file`, `document_owner_not_allowed`, `document_invalid`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    document_library_file: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                document_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description The document's content, shown inline under its library name. Each download is recorded (`document.downloaded`) with who asked */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/octet-stream": unknown;
                };
            };
            /** @description Document not found or its record not readable (`document_not_found`, `record_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    document_library_downloads: {
        parameters: {
            query?: {
                record_id?: string;
                user_id?: string;
                customers_only?: boolean;
                from?: string;
                to?: string;
                page?: number;
                per_page?: number;
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Downloads of documents, newest first: the file, the owner, who downloaded it (a user or a person of the customer area) and from which IP. Filtered by owner record, user, customer area and day (`from`, `to`, in the company's time zone). Needs `document_library.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Page_DocumentDownload"];
                };
            };
            /** @description Missing permission (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    document_library_inbox: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Files waiting for a person: not recognized, owner not found, information missing or older than the one kept. Newest first, up to 500. Needs `document_library.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_DocumentInboxItemResponse"];
                };
            };
        };
    };
    document_library_inbox_count: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description How many files are waiting for a person */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_DocumentInboxCountResponse"];
                };
            };
        };
    };
    document_library_reprocess: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Every pending file is read again with the current types and rules: the ones that can now be placed are kept, the others stay pending with the new suggestion. Needs `document_library.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_DocumentReprocessed"];
                };
            };
            /** @description Missing permission (`permission_denied`) */
            403: {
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
    document_library_discard: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                item_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description The file is left out of the library */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Pending file not found (`document_inbox_item_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Already handled (`document_inbox_item_closed`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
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
    document_library_inbox_file: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                item_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description The pending file's content, shown inline */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/octet-stream": unknown;
                };
            };
            /** @description Pending file not found (`document_inbox_item_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    document_library_resolve: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                item_id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DocumentResolveRequest"];
            };
        };
        responses: {
            /** @description The file is kept with the chosen type, owner and values (`document.created`); values left out are read from the file again */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_LibraryDocumentResponse"];
                };
            };
            /** @description Pending file or type not found (`document_inbox_item_not_found`, `document_type_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Already handled (`document_inbox_item_closed`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The type is not kept for this kind of record, or information is missing (`document_owner_not_allowed`, `document_invalid`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    document_library_inbox_text: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                item_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description The beginning of the text read from the pending file, as the rules see it; null when there is none (an image, for example). Needs `document_library.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_DocumentInboxText"];
                };
            };
            /** @description Pending file not found (`document_inbox_item_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Already handled (`document_inbox_item_closed`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    document_library_matrix: {
        parameters: {
            query: {
                record_type: string;
                search?: string;
                situation?: "missing" | "expired" | "expiring";
                page?: number;
                per_page?: number;
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Records of a kind with the situation of each expected document type: `missing`, `expired`, `due_5`, `due_15`, `expiring` (inside the warning window of the type) or `valid`. Only records the caller can read are listed. `situation` (`missing`, `expired` or `expiring`) keeps the records with at least one expected type in it, looking at up to 20,000 records */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Page_DocumentMatrixRow"];
                };
            };
            /** @description Missing permission (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    document_library_owner_rules: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description How the owner of a file received from a watched folder is found from its path: a pattern with a `value` group, and the field of a kind of record that holds that value (for example an ERP code). Tried in order, before the identifiers in the text. Needs `document_library.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_DocumentOwnerRule"];
                };
            };
        };
    };
    document_library_save_owner_rules: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DocumentOwnerRulesRequest"];
            };
        };
        responses: {
            /** @description Folder owner rules replaced */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_DocumentOwnerRule"];
                };
            };
            /** @description Invalid pattern, kind of record or field (`document_owner_rules_invalid`) */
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
    document_library_record: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                record_type: string;
                record_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description The document types kept for this kind of record and the record's documents, current and replaced, newest first. Needs `document_library.read` and read access to the record */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_LibraryRecordDocumentsResponse"];
                };
            };
            /** @description Record not found or not readable (`record_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    document_library_types: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Document types with their recognition rules, extraction patterns, validity and versioning. Needs `document_library.read` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_DocumentTypeResponse"];
                };
            };
            /** @description Missing `document_library.read` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    document_library_create_type: {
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
                "application/json": components["schemas"]["DocumentTypeRequest"];
            };
        };
        responses: {
            /** @description Document type created (`document_type.created`). Needs `document_library.manage` */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_DocumentTypeResponse"];
                };
            };
            /** @description Another type uses this key (`document_type_key_taken`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Invalid fields, rules or patterns (`document_type_invalid`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    document_library_test_type: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path?: never;
            cookie?: never;
        };
        /** @description Field `file` (a PDF) and, to try a type before saving it, `type` with the type as JSON */
        requestBody?: {
            content: {
                "multipart/form-data": unknown;
            };
        };
        responses: {
            /** @description What the library would do with the file: the text it read, the type that matched (or whether the given type's rules match), the owner it found, the identifiers in the text, the dates and values it extracted and the file name it would give. Nothing is stored. Needs `document_library.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_DocumentTestResponse"];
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
            /** @description Missing file or invalid type (`validation_error`, `document_type_invalid`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    document_library_update_type: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                type_id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["DocumentTypeRequest"];
            };
        };
        responses: {
            /** @description Document type saved (`document_type.updated`). Documents already kept are not reclassified */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_DocumentTypeResponse"];
                };
            };
            /** @description Type not found (`document_type_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Another type uses this key (`document_type_key_taken`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Invalid fields, rules or patterns (`document_type_invalid`) */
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
    document_library_delete_type: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                type_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Document type deleted (`document_type.deleted`) */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Type not found (`document_type_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Documents of this type exist; deactivate it instead (`document_type_in_use`) */
            409: {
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
