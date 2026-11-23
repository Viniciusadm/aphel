export interface paths {
    "/api/v1/sla/clocks": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["sla_clocks_list"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/sla/policies": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["sla_policies_list"];
        put?: never;
        post: operations["sla_policies_create"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/sla/policies/{policy_id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        delete: operations["sla_policies_delete"];
        options?: never;
        head?: never;
        patch: operations["sla_policies_update"];
        trace?: never;
    };
}
export type webhooks = Record<string, never>;
export interface components {
    schemas: {
        ClockResponse: {
            completed_at?: string | null;
            due_at: string;
            /** @example warning */
            level: string;
            /** @example resolution */
            metric: string;
            paused_at?: string | null;
            /** Format: int32 */
            paused_minutes: number;
            policy_id: string;
            started_at: string;
            /** @example running */
            state: string;
            /** Format: int32 */
            target_minutes: number;
        };
        TargetBody: {
            /**
             * Format: int32
             * @example 90
             */
            critical_percent: number;
            /** @example resolution */
            metric: string;
            /**
             * Format: int32
             * @example 480
             */
            minutes: number;
            /**
             * Format: int32
             * @example 70
             */
            warning_percent: number;
        };
        PolicyResponse: {
            calendar_id?: string | null;
            created_at: string;
            id: string;
            is_active: boolean;
            /**
             * @example {
             *       "priority": [
             *         "urgent",
             *         "high"
             *       ]
             *     }
             */
            match_rules: {
                [key: string]: string[];
            };
            name: string;
            paused_stage_ids: string[];
            /** Format: int32 */
            position: number;
            /** @example tickets.ticket */
            record_type: string;
            targets: components["schemas"]["TargetBody"][];
            updated_at: string;
        };
        Data_PolicyResponse: {
            data: {
                calendar_id?: string | null;
                created_at: string;
                id: string;
                is_active: boolean;
                /**
                 * @example {
                 *       "priority": [
                 *         "urgent",
                 *         "high"
                 *       ]
                 *     }
                 */
                match_rules: {
                    [key: string]: string[];
                };
                name: string;
                paused_stage_ids: string[];
                /** Format: int32 */
                position: number;
                /** @example tickets.ticket */
                record_type: string;
                targets: components["schemas"]["TargetBody"][];
                updated_at: string;
            };
        };
        SavePolicyRequest: {
            calendar_id?: string | null;
            is_active?: boolean | null;
            match_rules?: {
                [key: string]: string[];
            } | null;
            name?: string | null;
            paused_stage_ids?: string[] | null;
            /** Format: int32 */
            position?: number | null;
            record_type?: string | null;
            targets?: components["schemas"]["TargetBody"][] | null;
        };
        Data_Vec_PolicyResponse: {
            data: {
                calendar_id?: string | null;
                created_at: string;
                id: string;
                is_active: boolean;
                /**
                 * @example {
                 *       "priority": [
                 *         "urgent",
                 *         "high"
                 *       ]
                 *     }
                 */
                match_rules: {
                    [key: string]: string[];
                };
                name: string;
                paused_stage_ids: string[];
                /** Format: int32 */
                position: number;
                /** @example tickets.ticket */
                record_type: string;
                targets: components["schemas"]["TargetBody"][];
                updated_at: string;
            }[];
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
        Data_Vec_ClockResponse: {
            data: {
                completed_at?: string | null;
                due_at: string;
                /** @example warning */
                level: string;
                /** @example resolution */
                metric: string;
                paused_at?: string | null;
                /** Format: int32 */
                paused_minutes: number;
                policy_id: string;
                started_at: string;
                /** @example running */
                state: string;
                /** Format: int32 */
                target_minutes: number;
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
    sla_clocks_list: {
        parameters: {
            query: {
                /** @example tickets.ticket */
                record_type: string;
                record_id: string;
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description SLA clocks of a record you can read: target, due time in working hours, pauses, state (`running`, `paused`, `met`, `breached`, `canceled`) and level (`normal`, `warning`, `critical`, `breached`), refreshed every minute */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_ClockResponse"];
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
    sla_policies_list: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description SLA policies by kind of record and position. The first active policy whose rules match a new record starts its clocks. Needs `settings.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_PolicyResponse"];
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
    sla_policies_create: {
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
                "application/json": components["schemas"]["SavePolicyRequest"];
            };
        };
        responses: {
            /** @description Policy created (`sla_policy.created`). `match_rules` maps a field to accepted values (empty or absent = any); `targets` lists `first_response` and/or `resolution` with minutes of working time and the attention and critical percentages; `paused_stage_ids` are open stages where the clocks stop (waiting for the requester, for example); `calendar_id` picks a business calendar, otherwise the calendar of the record's team or of the company is used */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_PolicyResponse"];
                };
            };
            /** @description Name taken (`sla_policy_name_taken`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Invalid fields (`validation_error`) or 200 policies already (`too_many_sla_policies`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    sla_policies_delete: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                /** @description Policy id */
                policy_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Policy and its clocks removed (`sla_policy.deleted`) */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Policy not found (`sla_policy_not_found`) */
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
    sla_policies_update: {
        parameters: {
            query?: never;
            header?: {
                /** @description `updated_at` as read */
                "If-Match"?: string | null;
            };
            path: {
                /** @description Policy id */
                policy_id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["SavePolicyRequest"];
            };
        };
        responses: {
            /** @description Policy updated (`sla_policy.updated`). Clocks already running keep the targets they started with */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_PolicyResponse"];
                };
            };
            /** @description Policy not found (`sla_policy_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Name taken (`sla_policy_name_taken`) or changed since (`version_conflict`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Invalid fields (`validation_error`) */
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
