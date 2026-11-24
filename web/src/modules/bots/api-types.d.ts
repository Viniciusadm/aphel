export interface paths {
    "/api/v1/bots/conversations/{id}/sessions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["bots_conversation_sessions"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/bots/flows": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["bots_flows_list"];
        put?: never;
        post: operations["bots_flows_create"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/bots/flows/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put: operations["bots_flows_update"];
        post?: never;
        delete: operations["bots_flows_delete"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/bots/sessions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["bots_sessions_recent"];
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
        BotSessionResponse: {
            conversation_id: string;
            /** Format: date-time */
            ended_at?: string | null;
            flow_id: string;
            /** @example Atendimento WhatsApp */
            flow_name: string;
            id: string;
            outcome_note?: string | null;
            profile_key?: string | null;
            /** Format: date-time */
            started_at: string;
            /** @example handoff */
            status: string;
            steps: components["schemas"]["BotStepResponse"][];
        };
        BotStepResponse: {
            /** Format: date-time */
            created_at: string;
            input?: string | null;
            /** @example choice */
            kind: string;
            output?: Record<string, never> | null;
            /** Format: int32 */
            position: number;
        };
        BotOptionAction: {
            menu: string;
            /** @enum {string} */
            type: "menu";
        } | {
            end?: boolean;
            text: string;
            /** @enum {string} */
            type: "message";
        } | {
            agent_id: string;
            goal?: string | null;
            /** @enum {string} */
            type: "agent";
        } | {
            open_ticket?: boolean;
            /** @enum {string} */
            type: "handoff";
        };
        BotProfile: {
            condition?: null | components["schemas"]["FilterNode"];
            /** @example customers */
            key: string;
            /** @example main */
            menu: string;
            /** @example Clientes */
            name: string;
        };
        FilterNode: components["schemas"]["FilterGroup"] | components["schemas"]["FilterCondition"] | components["schemas"]["FilterRelated"];
        FilterRelated: {
            related: components["schemas"]["RelatedFilter"];
        };
        RelatedFilter: {
            filter: components["schemas"]["FilterNode"];
            none?: boolean;
            /** @example organization_profile.organization */
            relationship: string;
        };
        FilterCondition: {
            /** @example name */
            field: string;
            operator: components["schemas"]["FilterOperator"];
            value?: unknown;
        };
        /** @enum {string} */
        FilterOperator: "eq" | "neq" | "contains" | "not_contains" | "starts_with" | "gt" | "gte" | "lt" | "lte" | "between" | "in" | "not_in" | "is_empty" | "is_not_empty" | "today" | "yesterday" | "tomorrow" | "this_week" | "last_week" | "next_week" | "this_month" | "last_month" | "next_month" | "this_year" | "within_last_days" | "within_next_days" | "older_than_days" | "anniversary" | "in_saved_filter" | "in_group";
        FilterGroup: {
            conditions: components["schemas"]["FilterNode"][];
            op: components["schemas"]["LogicalOperator"];
        };
        /** @enum {string} */
        LogicalOperator: "and" | "or";
        BotMenuOption: {
            action: components["schemas"]["BotOptionAction"];
            description?: string | null;
            /** @example boleto */
            key: string;
            /** @example 2ª via de boleto */
            label: string;
        };
        BotMenu: {
            button?: string | null;
            /** @example main */
            key: string;
            options: components["schemas"]["BotMenuOption"][];
            /** @example Como posso ajudar? */
            text: string;
        };
        BotFlowDefinition: {
            fallback: string;
            greeting?: string | null;
            handoff_keywords?: string[];
            handoff_message: string;
            /** Format: int32 */
            idle_minutes?: number;
            /** Format: int32 */
            max_misses?: number;
            menus: components["schemas"]["BotMenu"][];
            profiles: components["schemas"]["BotProfile"][];
        };
        BotFlowResponse: {
            channel_ids: string[];
            definition: components["schemas"]["BotFlowDefinition"];
            enabled: boolean;
            id: string;
            /** @example Atendimento WhatsApp */
            name: string;
            /** Format: int32 */
            position: number;
            /** Format: int32 */
            version: number;
        };
        Data_BotFlowResponse: {
            data: {
                channel_ids: string[];
                definition: components["schemas"]["BotFlowDefinition"];
                enabled: boolean;
                id: string;
                /** @example Atendimento WhatsApp */
                name: string;
                /** Format: int32 */
                position: number;
                /** Format: int32 */
                version: number;
            };
        };
        BotFlowInput: {
            channel_ids?: string[];
            definition: components["schemas"]["BotFlowDefinition"];
            enabled: boolean;
            /** @example Atendimento WhatsApp */
            name: string;
            /** Format: int32 */
            position?: number;
            /** Format: int32 */
            version?: number | null;
        };
        Data_Vec_BotFlowResponse: {
            data: {
                channel_ids: string[];
                definition: components["schemas"]["BotFlowDefinition"];
                enabled: boolean;
                id: string;
                /** @example Atendimento WhatsApp */
                name: string;
                /** Format: int32 */
                position: number;
                /** Format: int32 */
                version: number;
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
        Data_Vec_BotSessionResponse: {
            data: {
                conversation_id: string;
                /** Format: date-time */
                ended_at?: string | null;
                flow_id: string;
                /** @example Atendimento WhatsApp */
                flow_name: string;
                id: string;
                outcome_note?: string | null;
                profile_key?: string | null;
                /** Format: date-time */
                started_at: string;
                /** @example handoff */
                status: string;
                steps: components["schemas"]["BotStepResponse"][];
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
    bots_conversation_sessions: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                /** @description Conversation id */
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description What the bot did in one conversation, newest first */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_BotSessionResponse"];
                };
            };
            /** @description Missing `bots.read` (`permission_denied`) */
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
    bots_flows_list: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Every bot, in the order they are tried for a channel */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_BotFlowResponse"];
                };
            };
            /** @description Missing `bots.manage` (`permission_denied`) */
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
    bots_flows_create: {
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
                "application/json": components["schemas"]["BotFlowInput"];
            };
        };
        responses: {
            /** @description Bot created (`bots.flow_created`) */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_BotFlowResponse"];
                };
            };
            /** @description Missing `bots.manage` (`permission_denied`) */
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
            /** @description Missing texts, unknown menus or agents, repeated keys or unreadable conditions (`bots_invalid_flow`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    bots_flows_update: {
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
                "application/json": components["schemas"]["BotFlowInput"];
            };
        };
        responses: {
            /** @description Bot replaced (`bots.flow_updated`); conversations already with the bot keep going with the new version */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_BotFlowResponse"];
                };
            };
            /** @description Missing `bots.manage` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Bot not found (`bots_flow_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Someone changed it in the meantime (`bots_flow_changed`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Invalid bot (`bots_invalid_flow`) */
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
    bots_flows_delete: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Bot removed (`bots.flow_deleted`); conversations it was handling pass to people on their next message */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Missing `bots.manage` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Bot not found (`bots_flow_not_found`) */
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
    bots_sessions_recent: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description The latest bot conversations with every step, newest first */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_BotSessionResponse"];
                };
            };
            /** @description Missing `bots.read` (`permission_denied`) */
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
}
