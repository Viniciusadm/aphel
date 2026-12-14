export interface paths {
    "/api/v1/esign/check": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** @description Asks a provider that signs by itself who would sign a document of the record, so what is missing (for example a digital certificate that is absent or expired) is known before sending; for other providers the list is empty. Requires `esign.send` and read access to the record. */
        get: operations["esign_check"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/esign/queue": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** @description Signature requests of every record, newest first, by `group`: `pending` (default), `completed` or `failed` (not delivered, refused or expired). `search` matches the file name and the signers' names and e-mails. Requests of records the caller cannot read are left out of the page. Requires `esign.view` (or `esign.send`). */
        get: operations["esign_queue"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/esign/requests": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** @description Signature requests of a record, newest first (up to 100). Requires `esign.view` (or `esign.send`) and read access to the record. */
        get: operations["esign_requests_list"];
        put?: never;
        /** @description Queues a PDF attached to any record for electronic signature and publishes `esign.queued`. The worker reauthorizes the request, sends it to the provider (a plugin contributing to `documents.signature_provider`; `provider` may be left out when only one is installed) and publishes `esign.sent` after confirmation. `ordered` asks the signers to sign one after another, in the order given, when the provider supports it. The initial status is `queued`; `delivery_unknown` means provider confirmation is pending or uncertain and must be checked before submitting another request. `related_type`/`related_id` (optional) tie the request to another readable record (for example the quote a PDF was generated from) and go in the event payload. Requires `esign.send` and read access to the record and the file. No legal validity of its own: the validity is the provider's. */
        post: operations["esign_requests_create"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/esign/requests/{request_id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["esign_requests_get"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/esign/requests/{request_id}/cancel": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** @description Cancels a queued request locally or queues cancellation of a sent request (`cancel_pending`, `esign.cancel_queued`). The worker publishes `esign.cancelled` after the provider confirms it. Requires `esign.send`. */
        post: operations["esign_requests_cancel"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/esign/requests/{request_id}/email": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** @description Sends the signed PDF of a request by e-mail, from the company's SMTP, to up to 10 addresses, one message each, and publishes `esign.signed_file_emailed`. Requires `esign.send` and read access to the record and the file. */
        post: operations["esign_requests_email"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/esign/status": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** @description The signature providers installed by plugins (key, name, whether they collect signatures in order and the largest PDF they take) and whether at least one exists. Requires `esign.view` or `esign.send`. */
        get: operations["esign_status"];
        put?: never;
        post?: never;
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
        ContactResponse: {
            address_city?: string | null;
            address_complement?: string | null;
            address_country?: string | null;
            address_district?: string | null;
            address_number?: string | null;
            address_postal_code?: string | null;
            address_state?: string | null;
            address_street?: string | null;
            /** @example 2026-10-20T13:45:00Z */
            archived_at?: string | null;
            company?: null | components["schemas"]["CompanyReferenceResponse"];
            company_id?: string | null;
            /** @example 2026-10-20T13:45:00Z */
            created_at: string;
            created_by?: string | null;
            custom_fields: Record<string, never>;
            email?: string | null;
            first_name: string;
            id: string;
            /** Format: int64 */
            interaction_count: number;
            job_title?: string | null;
            /** @example 2026-10-20T13:45:00Z */
            last_contacted_at?: string | null;
            last_contacted_by?: string | null;
            /** @example 2026-10-20T13:45:00Z */
            last_email_received_at?: string | null;
            /** @example 2026-10-20T13:45:00Z */
            last_email_sent_at?: string | null;
            last_name?: string | null;
            mobile?: string | null;
            name: string;
            notes?: string | null;
            owner?: null | components["schemas"]["OwnerResponse"];
            owner_id?: string | null;
            phone?: string | null;
            possible_duplicates?: components["schemas"]["DuplicateMatchResponse"][] | null;
            source?: string | null;
            tax_id?: string | null;
            /** @example 2026-10-20T13:45:00Z */
            updated_at: string;
        } & {
            [key: string]: unknown;
        };
        DuplicateMatchResponse: {
            record_id: string;
            /**
             * @example [
             *       "email"
             *     ]
             */
            rules: string[];
            title: string;
        };
        OwnerResponse: {
            display_name: string;
            id: string;
        };
        CompanyReferenceResponse: {
            code?: string | null;
            domain?: string | null;
            id: string;
            name: string;
        };
        DealResponse: {
            /** @example 15000.50 */
            amount?: string | null;
            amount_base?: string | null;
            archived_at?: string | null;
            arr?: string | null;
            closed_at?: string | null;
            company?: null | components["schemas"]["DealNamedResponse"];
            company_id?: string | null;
            contact?: null | components["schemas"]["DealNamedResponse"];
            contact_id?: string | null;
            contract_end?: string | null;
            contract_start?: string | null;
            created_at: string;
            created_by?: string | null;
            /** @example BRL */
            currency: string;
            custom_fields: Record<string, never>;
            /**
             * Format: int64
             * @example 12
             */
            days_in_stage: number;
            exchange_rate?: string | null;
            /** @example 2026-12-31 */
            expected_close_date?: string | null;
            id: string;
            is_rotting: boolean;
            last_activity_at?: string | null;
            lost_reason?: null | components["schemas"]["DealNamedResponse"];
            lost_reason_id?: string | null;
            lost_reason_note?: string | null;
            mrr?: string | null;
            owner?: null | components["schemas"]["DealOwnerResponse"];
            owner_id?: string | null;
            pipeline_id: string;
            /** Format: int32 */
            probability?: number | null;
            renewal_of_deal_id?: string | null;
            rotting_at?: string | null;
            source?: string | null;
            stage: components["schemas"]["DealStageResponse"];
            stage_entered_at: string;
            stage_id: string;
            status: components["schemas"]["DealStatus"];
            tcv?: string | null;
            /** @example Acme onboarding */
            title: string;
            updated_at: string;
        } & {
            [key: string]: unknown;
        };
        /** @enum {string} */
        DealStatus: "open" | "won" | "lost";
        DealStageResponse: {
            id: string;
            kind: components["schemas"]["StageKind"];
            name: string;
            /** Format: int32 */
            probability: number;
            /**
             * Format: int32
             * @example 7
             */
            rotting_days?: number | null;
        };
        /** @enum {string} */
        StageKind: "open" | "done" | "canceled";
        DealOwnerResponse: {
            display_name: string;
            id: string;
        };
        DealNamedResponse: {
            code?: string | null;
            id: string;
            name: string;
        };
        Data_EsignStatus: {
            data: {
                configured: boolean;
                legal_notice: string;
                providers: components["schemas"]["EsignProvider"][];
            };
        };
        EsignProvider: {
            /** @example clicksign */
            key: string;
            /** @example Clicksign */
            label: string;
            /** Format: int64 */
            max_file_bytes: number;
            ordered: boolean;
            self_signing: boolean;
        };
        EsignStatus: {
            configured: boolean;
            legal_notice: string;
            providers: components["schemas"]["EsignProvider"][];
        };
        EsignEmailRequest: {
            message?: string | null;
            recipients: string[];
        };
        Data_EsignRequest: {
            data: {
                completed_at?: string | null;
                created_at: string;
                created_by: string;
                file_id: string;
                file_name: string;
                id: string;
                message?: string | null;
                ordered: boolean;
                /** @example clicksign */
                provider: string;
                record_id: string;
                /** @example deals.deal */
                record_type: string;
                related_id?: string | null;
                related_type?: string | null;
                signed_file_id?: string | null;
                signers: components["schemas"]["EsignSigner"][];
                /** @example sent */
                status: string;
                updated_at: string;
            };
        };
        EsignSigner: {
            contact_id?: string | null;
            email: string;
            id: string;
            name: string;
            refused_at?: string | null;
            signed_at?: string | null;
            /** @example pending */
            status: string;
        };
        EsignRequest: {
            completed_at?: string | null;
            created_at: string;
            created_by: string;
            file_id: string;
            file_name: string;
            id: string;
            message?: string | null;
            ordered: boolean;
            /** @example clicksign */
            provider: string;
            record_id: string;
            /** @example deals.deal */
            record_type: string;
            related_id?: string | null;
            related_type?: string | null;
            signed_file_id?: string | null;
            signers: components["schemas"]["EsignSigner"][];
            /** @example sent */
            status: string;
            updated_at: string;
        };
        CreateEsignRequest: {
            file_id: string;
            message?: string | null;
            ordered?: boolean;
            /** @example clicksign */
            provider?: string | null;
            record_id: string;
            /** @example deals.deal */
            record_type: string;
            related_id?: string | null;
            /** @example quotes.quote */
            related_type?: string | null;
            signers?: components["schemas"]["EsignSignerInput"][];
        };
        EsignSignerInput: {
            contact_id?: string | null;
            email: string;
            name: string;
        };
        Data_Vec_EsignRequest: {
            data: {
                completed_at?: string | null;
                created_at: string;
                created_by: string;
                file_id: string;
                file_name: string;
                id: string;
                message?: string | null;
                ordered: boolean;
                /** @example clicksign */
                provider: string;
                record_id: string;
                /** @example deals.deal */
                record_type: string;
                related_id?: string | null;
                related_type?: string | null;
                signed_file_id?: string | null;
                signers: components["schemas"]["EsignSigner"][];
                /** @example sent */
                status: string;
                updated_at: string;
            }[];
        };
        Page_EsignQueueItem: {
            data: {
                record_title: string;
                request: components["schemas"]["EsignRequest"];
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
        EsignQueueItem: {
            record_title: string;
            request: components["schemas"]["EsignRequest"];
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
        Data_EsignCheck: {
            data: {
                signers: string[];
            };
        };
        EsignCheck: {
            signers: string[];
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
    esign_check: {
        parameters: {
            query: {
                record_type: string;
                record_id: string;
                provider?: string | null;
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Who would sign */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_EsignCheck"];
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
            /** @description Record not found (`esign_record_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The provider cannot sign for this record (`esign_provider_rejected`) or none was chosen (`esign_provider_required`) */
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
            /** @description Provider not configured or unavailable (`esign_not_configured`, `esign_provider_unavailable`) */
            503: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    esign_queue: {
        parameters: {
            query?: {
                /** @example pending */
                group?: string | null;
                search?: string | null;
                page?: number;
                per_page?: number;
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Signature requests with the record title */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Page_EsignQueueItem"];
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
            /** @description Module disabled (`module_disabled`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Unknown group (`esign_invalid_request`) */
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
    esign_requests_list: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                /** @example deals.deal */
                record_type: string;
                record_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Signature requests */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_EsignRequest"];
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
            /** @description Record not found or not visible (`esign_record_not_found`) or module disabled (`module_disabled`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Invalid record (`esign_invalid_request`) */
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
    esign_requests_create: {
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
                "application/json": components["schemas"]["CreateEsignRequest"];
            };
        };
        responses: {
            /** @description Request queued */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_EsignRequest"];
                };
            };
            /** @description Missing `esign.send` or no access to the file (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Record not found (`esign_record_not_found`), related record not found (`esign_related_not_found`), file not found or module disabled (`module_disabled`) */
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
            /** @description Invalid request (`esign_invalid_request`), several providers and none chosen (`esign_provider_required`), order not supported by the provider (`esign_order_unsupported`), file not attached to the record (`esign_file_not_attached`), not a PDF (`esign_file_not_pdf`), above the provider limit (`esign_file_too_large`) or refused by the provider (`esign_provider_rejected`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
            /** @description No provider installed or provider not configured (`esign_not_configured`), credentials refused (`esign_provider_unauthorized`) or provider unavailable (`esign_provider_unavailable`) */
            503: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    esign_requests_get: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                /** @description Signature request id */
                request_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Signature request */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_EsignRequest"];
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
            /** @description Request not found (`esign_request_not_found`), record not visible (`esign_record_not_found`) or module disabled (`module_disabled`) */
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
    esign_requests_cancel: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                /** @description Signature request id */
                request_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Request cancelled locally or cancellation queued */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_EsignRequest"];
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
            /** @description Request not found (`esign_request_not_found`) or module disabled (`module_disabled`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Request already closed (`esign_request_closed`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Refused by the provider (`esign_provider_rejected`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
            /** @description Provider not configured or unavailable (`esign_not_configured`, `esign_provider_unauthorized`, `esign_provider_unavailable`) */
            503: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    esign_requests_email: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                /** @description Signature request id */
                request_id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["EsignEmailRequest"];
            };
        };
        responses: {
            /** @description E-mail sent */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_EsignRequest"];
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
            /** @description Request not found (`esign_request_not_found`) or record not visible (`esign_record_not_found`) */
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
            /** @description Invalid addresses or message (`esign_invalid_request`) or e-mail not configured (`mail_not_configured`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
            /** @description No signed file yet (`esign_signed_document_unavailable`) */
            503: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
        };
    };
    esign_status: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Module status */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_EsignStatus"];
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
            /** @description Module disabled (`module_disabled`) */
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
}
