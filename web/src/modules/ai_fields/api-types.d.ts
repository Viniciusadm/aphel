export interface paths {
    "/api/v1/ai-fields/decisions/{id}/accept": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["ai_fields_decision_accept"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-fields/decisions/{id}/dismiss": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["ai_fields_decision_dismiss"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-fields/examples": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_fields_examples_list"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-fields/examples/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch: operations["ai_fields_example_edit"];
        trace?: never;
    };
    "/api/v1/ai-fields/examples/{id}/approve": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["ai_fields_example_approve"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-fields/examples/{id}/reject": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["ai_fields_example_reject"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-fields/fill": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["ai_fields_fill"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-fields/records/{record_type}/{record_id}/decisions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_fields_record_decisions"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-fields/rules": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_fields_rules_list"];
        put: operations["ai_fields_rules_save"];
        post?: never;
        delete: operations["ai_fields_rules_reset"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-fields/rules/choices": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_fields_rules_choices"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-fields/suggestions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_fields_suggestions"];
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
        ExampleResponse: {
            ai_label?: string | null;
            ai_value?: unknown;
            correct_label?: string | null;
            correct_value?: unknown;
            /** Format: date-time */
            created_at: string;
            created_by?: string | null;
            /** @example service_id */
            field_key: string;
            /** @example Serviço */
            field_label: string;
            id: string;
            input_text: string;
            note?: string | null;
            /** @example Chamados */
            record_label: string;
            /** @example tickets.ticket */
            record_type: string;
            /** Format: date-time */
            reviewed_at?: string | null;
            reviewed_by?: string | null;
            /** @example pending */
            status: string;
            /** Format: date-time */
            updated_at: string;
            /**
             * Format: int32
             * @example 1
             */
            version: number;
        };
        DecisionResponse: {
            call_id?: string | null;
            /**
             * Format: int32
             * @example 62
             */
            confidence: number;
            /** Format: date-time */
            created_at: string;
            /** @example service_id */
            field_key: string;
            /** @example Serviço */
            field_label: string;
            id: string;
            /** @example classify */
            kind: string;
            /** @example deepseek-chat */
            model: string;
            rationale?: string | null;
            record_id: string;
            record_label?: string | null;
            /** @example tickets.ticket */
            record_type: string;
            /** Format: date-time */
            resolved_at?: string | null;
            /** @example suggested */
            status: string;
            /**
             * Format: int32
             * @example 75
             */
            threshold: number;
            value?: unknown;
            /** @example Segunda via de boleto */
            value_label?: string | null;
        };
        RecordTypeChoice: {
            fields: components["schemas"]["FieldChoice"][];
            /** @example Chamados */
            label: string;
            /** @example tickets.ticket */
            record_type: string;
        };
        FieldChoice: {
            /** @example service_id */
            key: string;
            /**
             * @example [
             *       "classify"
             *     ]
             */
            kinds: string[];
            /** @example Serviço */
            label: string;
        };
        RuleResponse: {
            customized: boolean;
            enabled: boolean;
            /** @example service_id */
            field_key: string;
            /** @example Serviço */
            field_label: string;
            has_default: boolean;
            instructions: string;
            /** @example classify */
            kind: string;
            /** @example Chamados */
            record_label: string;
            /** @example tickets.ticket */
            record_type: string;
            /**
             * Format: int32
             * @example 75
             */
            threshold: number;
        };
        Data_Vec_RecordTypeChoice: {
            data: {
                fields: components["schemas"]["FieldChoice"][];
                /** @example Chamados */
                label: string;
                /** @example tickets.ticket */
                record_type: string;
            }[];
        };
        RuleInput: {
            enabled: boolean;
            /** @example service_id */
            field_key: string;
            instructions?: string | null;
            /** @example classify */
            kind: string;
            /** @example tickets.ticket */
            record_type: string;
            /**
             * Format: int32
             * @example 75
             */
            threshold: number;
        };
        Data_Vec_RuleResponse: {
            data: {
                customized: boolean;
                enabled: boolean;
                /** @example service_id */
                field_key: string;
                /** @example Serviço */
                field_label: string;
                has_default: boolean;
                instructions: string;
                /** @example classify */
                kind: string;
                /** @example Chamados */
                record_label: string;
                /** @example tickets.ticket */
                record_type: string;
                /**
                 * Format: int32
                 * @example 75
                 */
                threshold: number;
            }[];
        };
        Data_Vec_DecisionResponse: {
            data: {
                call_id?: string | null;
                /**
                 * Format: int32
                 * @example 62
                 */
                confidence: number;
                /** Format: date-time */
                created_at: string;
                /** @example service_id */
                field_key: string;
                /** @example Serviço */
                field_label: string;
                id: string;
                /** @example classify */
                kind: string;
                /** @example deepseek-chat */
                model: string;
                rationale?: string | null;
                record_id: string;
                record_label?: string | null;
                /** @example tickets.ticket */
                record_type: string;
                /** Format: date-time */
                resolved_at?: string | null;
                /** @example suggested */
                status: string;
                /**
                 * Format: int32
                 * @example 75
                 */
                threshold: number;
                value?: unknown;
                /** @example Segunda via de boleto */
                value_label?: string | null;
            }[];
        };
        FillRequest: {
            file_ids?: string[];
            record_id: string;
            /** @example tickets.ticket */
            record_type: string;
            text?: string | null;
        };
        ExampleReview: {
            /**
             * Format: int32
             * @example 1
             */
            version: number;
        };
        Data_ExampleResponse: {
            data: {
                ai_label?: string | null;
                ai_value?: unknown;
                correct_label?: string | null;
                correct_value?: unknown;
                /** Format: date-time */
                created_at: string;
                created_by?: string | null;
                /** @example service_id */
                field_key: string;
                /** @example Serviço */
                field_label: string;
                id: string;
                input_text: string;
                note?: string | null;
                /** @example Chamados */
                record_label: string;
                /** @example tickets.ticket */
                record_type: string;
                /** Format: date-time */
                reviewed_at?: string | null;
                reviewed_by?: string | null;
                /** @example pending */
                status: string;
                /** Format: date-time */
                updated_at: string;
                /**
                 * Format: int32
                 * @example 1
                 */
                version: number;
            };
        };
        ExampleInput: {
            correct_value?: unknown;
            note?: string | null;
            /**
             * Format: int32
             * @example 1
             */
            version: number;
        };
        Page_ExampleResponse: {
            data: {
                ai_label?: string | null;
                ai_value?: unknown;
                correct_label?: string | null;
                correct_value?: unknown;
                /** Format: date-time */
                created_at: string;
                created_by?: string | null;
                /** @example service_id */
                field_key: string;
                /** @example Serviço */
                field_label: string;
                id: string;
                input_text: string;
                note?: string | null;
                /** @example Chamados */
                record_label: string;
                /** @example tickets.ticket */
                record_type: string;
                /** Format: date-time */
                reviewed_at?: string | null;
                reviewed_by?: string | null;
                /** @example pending */
                status: string;
                /** Format: date-time */
                updated_at: string;
                /**
                 * Format: int32
                 * @example 1
                 */
                version: number;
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
        ErrorEnvelope: {
            error: components["schemas"]["ErrorBody"];
        };
        ErrorBody: {
            /** @example validation_error */
            code: string;
            details?: Record<string, never> | null;
            message: string;
        };
        Data_DecisionResponse: {
            data: {
                call_id?: string | null;
                /**
                 * Format: int32
                 * @example 62
                 */
                confidence: number;
                /** Format: date-time */
                created_at: string;
                /** @example service_id */
                field_key: string;
                /** @example Serviço */
                field_label: string;
                id: string;
                /** @example classify */
                kind: string;
                /** @example deepseek-chat */
                model: string;
                rationale?: string | null;
                record_id: string;
                record_label?: string | null;
                /** @example tickets.ticket */
                record_type: string;
                /** Format: date-time */
                resolved_at?: string | null;
                /** @example suggested */
                status: string;
                /**
                 * Format: int32
                 * @example 75
                 */
                threshold: number;
                value?: unknown;
                /** @example Segunda via de boleto */
                value_label?: string | null;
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
    ai_fields_decision_accept: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description The suggested value was written to the record by the person */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_DecisionResponse"];
                };
            };
            /** @description Suggestion not found or record not editable (`ai_fields_decision_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The suggestion was already handled (`ai_fields_decision_closed`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The AI found no value to accept (`ai_fields_decision_empty`) or the record refused it. `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    ai_fields_decision_dismiss: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Suggestion dismissed without changing the record (`ai_fields.suggestion_dismissed`) */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_DecisionResponse"];
                };
            };
            /** @description Suggestion not found or record not editable (`ai_fields_decision_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The suggestion was already handled (`ai_fields_decision_closed`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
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
    ai_fields_examples_list: {
        parameters: {
            query?: {
                /** @example pending */
                status?: string | null;
                page?: number;
                per_page?: number;
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Corrections people made to AI values, kept as examples once a reviewer approves them */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Page_ExampleResponse"];
                };
            };
            /** @description Missing `ai_fields.review` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Unknown status (`ai_fields_invalid_example`) */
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
    ai_fields_example_edit: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ExampleInput"];
            };
        };
        responses: {
            /** @description Correct value or reviewer note changed (`ai_fields.example_updated`); a new version */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_ExampleResponse"];
                };
            };
            /** @description Missing `ai_fields.review` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Example not found (`ai_fields_example_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Someone changed it in the meantime (`ai_fields_example_changed`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Value is not an option of the field or note too long (`ai_fields_invalid_example`) */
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
    ai_fields_example_approve: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ExampleReview"];
            };
        };
        responses: {
            /** @description Example approved (`ai_fields.example_approved`); the AI sees it in the next fills of this field */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_ExampleResponse"];
                };
            };
            /** @description Missing `ai_fields.review` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Example not found (`ai_fields_example_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Someone changed it in the meantime (`ai_fields_example_changed`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The example has no correct value yet (`ai_fields_invalid_example`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    ai_fields_example_reject: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ExampleReview"];
            };
        };
        responses: {
            /** @description Example rejected (`ai_fields.example_rejected`); the AI no longer sees it */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_ExampleResponse"];
                };
            };
            /** @description Missing `ai_fields.review` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Example not found (`ai_fields_example_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Someone changed it in the meantime (`ai_fields_example_changed`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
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
    ai_fields_fill: {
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
                "application/json": components["schemas"]["FillRequest"];
            };
        };
        responses: {
            /** @description Empty fields filled now; values the AI was not sure about wait in the review queue */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_DecisionResponse"];
                };
            };
            /** @description Record not found or not editable (`record_not_found`) */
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
            /** @description AI is not set up for filling fields (`ai_fields_not_configured`) or the provider failed */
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
    ai_fields_record_decisions: {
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
            /** @description The latest AI decision for each field of the record */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_DecisionResponse"];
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
    ai_fields_rules_list: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Fields the AI fills, by record type: the ones modules suggest and the ones the organization set up */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_RuleResponse"];
                };
            };
            /** @description Missing `ai_fields.manage` (`permission_denied`) */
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
    ai_fields_rules_save: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["RuleInput"];
            };
        };
        responses: {
            /** @description Rule saved (`ai_fields.rule_saved`); returns every rule */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_RuleResponse"];
                };
            };
            /** @description Missing `ai_fields.manage` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Unknown record type or field, a way of filling the field does not support, threshold above 100 or instructions too long (`ai_fields_invalid_rule`) */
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
    ai_fields_rules_reset: {
        parameters: {
            query: {
                record_type: string;
                field_key: string;
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Custom rule removed (`ai_fields.rule_reset`); a field a module suggests goes back to its default */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Missing `ai_fields.manage` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The field has no custom rule (`ai_fields_rule_not_found`) */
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
    ai_fields_rules_choices: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Record types and the fields the AI can fill on each, with the ways each field can be filled */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_RecordTypeChoice"];
                };
            };
            /** @description Missing `ai_fields.manage` (`permission_denied`) */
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
    ai_fields_suggestions: {
        parameters: {
            query?: {
                record_type?: string | null;
                limit?: number | null;
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Review queue: values the AI was not sure about, newest first, on records the person can read */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_DecisionResponse"];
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
