export interface paths {
    "/api/v1/ai-agents/agents": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_agents_list"];
        put?: never;
        post: operations["ai_agents_create"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-agents/agents/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put: operations["ai_agents_update"];
        post?: never;
        delete: operations["ai_agents_delete"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-agents/copilot": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_agents_copilot"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-agents/runs": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["ai_agents_run"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-agents/runs/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_agents_run_get"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-agents/tools": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_agents_tools"];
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
        StepResponse: {
            call_id?: string | null;
            /** Format: int32 */
            duration_ms: number;
            error?: string | null;
            input?: Record<string, never> | null;
            /** @example tool */
            kind: string;
            model?: string | null;
            output?: Record<string, never> | null;
            /** Format: int32 */
            position: number;
            /** Format: date-time */
            started_at: string;
            /** @example done */
            status: string;
            /** @example knowledge.search */
            tool?: string | null;
            /** @example Busca na base de conhecimento */
            tool_label?: string | null;
        };
        RunResponse: {
            agent_id: string;
            /** @example Copiloto de atendimento */
            agent_name: string;
            error?: string | null;
            /** Format: date-time */
            finished_at?: string | null;
            id: string;
            /** @example assisted */
            mode: string;
            output?: null | components["schemas"]["CopilotOutput"];
            record_id: string;
            /** @example tickets.ticket */
            record_type: string;
            requested_by?: string | null;
            result?: null | components["schemas"]["AutonomousOutput"];
            /** Format: date-time */
            started_at: string;
            /** @example done */
            status: string;
            steps: components["schemas"]["StepResponse"][];
        };
        AutonomousOutput: {
            note: string;
            /** @example resolved */
            outcome: string;
            summary: string;
        };
        CopilotOutput: {
            missing_information: components["schemas"]["MissingItem"][];
            next_steps: components["schemas"]["NextStep"][];
            reply: string;
            summary: string;
        };
        NextStep: {
            reason: string;
            /** @example Emitir a segunda via do boleto */
            title: string;
        };
        MissingItem: {
            /** @example Número do contrato */
            item: string;
            /** @example Pode me informar o número do contrato? */
            question: string;
        };
        CopilotState: {
            agents: components["schemas"]["AgentChoice"][];
            available: boolean;
            last_run?: null | components["schemas"]["RunResponse"];
            /** @example assisted */
            mode: string;
            /** @example manual_mode */
            reason?: string | null;
        };
        AgentChoice: {
            id: string;
            /** @example Copiloto de atendimento */
            name: string;
        };
        ToolInfo: {
            description: string;
            /** @example read */
            effect: string;
            for_customers: boolean;
            /** @example knowledge.search */
            key: string;
            /** @example Busca na base de conhecimento */
            label: string;
            permission?: string | null;
            runs_in_assisted_mode: boolean;
        };
        AgentResponse: {
            /** @example external */
            approval_scope: string;
            conditions?: null | components["schemas"]["FilterNode"];
            enabled: boolean;
            id: string;
            instructions?: string | null;
            /**
             * Format: int32
             * @example 6
             */
            max_steps: number;
            /** @example Copiloto de atendimento */
            name: string;
            /** Format: int32 */
            position: number;
            /** @example Chamados */
            record_label: string;
            /** @example tickets.ticket */
            record_type: string;
            requires_approval: boolean;
            success_conditions?: null | components["schemas"]["FilterNode"];
            /** @example strong */
            tier: string;
            /**
             * @example [
             *       "knowledge.search"
             *     ]
             */
            tools: string[];
            /** Format: int32 */
            version: number;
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
        Data_Vec_ToolInfo: {
            data: {
                description: string;
                /** @example read */
                effect: string;
                for_customers: boolean;
                /** @example knowledge.search */
                key: string;
                /** @example Busca na base de conhecimento */
                label: string;
                permission?: string | null;
                runs_in_assisted_mode: boolean;
            }[];
        };
        Data_RunResponse: {
            data: {
                agent_id: string;
                /** @example Copiloto de atendimento */
                agent_name: string;
                error?: string | null;
                /** Format: date-time */
                finished_at?: string | null;
                id: string;
                /** @example assisted */
                mode: string;
                output?: null | components["schemas"]["CopilotOutput"];
                record_id: string;
                /** @example tickets.ticket */
                record_type: string;
                requested_by?: string | null;
                result?: null | components["schemas"]["AutonomousOutput"];
                /** Format: date-time */
                started_at: string;
                /** @example done */
                status: string;
                steps: components["schemas"]["StepResponse"][];
            };
        };
        RunRequest: {
            agent_id?: string | null;
            record_id: string;
            /** @example tickets.ticket */
            record_type: string;
        };
        Data_CopilotState: {
            data: {
                agents: components["schemas"]["AgentChoice"][];
                available: boolean;
                last_run?: null | components["schemas"]["RunResponse"];
                /** @example assisted */
                mode: string;
                /** @example manual_mode */
                reason?: string | null;
            };
        };
        Data_AgentResponse: {
            data: {
                /** @example external */
                approval_scope: string;
                conditions?: null | components["schemas"]["FilterNode"];
                enabled: boolean;
                id: string;
                instructions?: string | null;
                /**
                 * Format: int32
                 * @example 6
                 */
                max_steps: number;
                /** @example Copiloto de atendimento */
                name: string;
                /** Format: int32 */
                position: number;
                /** @example Chamados */
                record_label: string;
                /** @example tickets.ticket */
                record_type: string;
                requires_approval: boolean;
                success_conditions?: null | components["schemas"]["FilterNode"];
                /** @example strong */
                tier: string;
                /**
                 * @example [
                 *       "knowledge.search"
                 *     ]
                 */
                tools: string[];
                /** Format: int32 */
                version: number;
            };
        };
        AgentInput: {
            /** @example external */
            approval_scope?: string;
            conditions?: null | components["schemas"]["FilterNode"];
            enabled: boolean;
            instructions?: string | null;
            /**
             * Format: int32
             * @example 6
             */
            max_steps?: number;
            /** @example Copiloto de atendimento */
            name: string;
            /** Format: int32 */
            position?: number;
            /** @example tickets.ticket */
            record_type: string;
            requires_approval?: boolean;
            success_conditions?: null | components["schemas"]["FilterNode"];
            /** @example strong */
            tier: string;
            tools?: string[];
            /** Format: int32 */
            version?: number | null;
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
        Data_Vec_AgentResponse: {
            data: {
                /** @example external */
                approval_scope: string;
                conditions?: null | components["schemas"]["FilterNode"];
                enabled: boolean;
                id: string;
                instructions?: string | null;
                /**
                 * Format: int32
                 * @example 6
                 */
                max_steps: number;
                /** @example Copiloto de atendimento */
                name: string;
                /** Format: int32 */
                position: number;
                /** @example Chamados */
                record_label: string;
                /** @example tickets.ticket */
                record_type: string;
                requires_approval: boolean;
                success_conditions?: null | components["schemas"]["FilterNode"];
                /** @example strong */
                tier: string;
                /**
                 * @example [
                 *       "knowledge.search"
                 *     ]
                 */
                tools: string[];
                /** Format: int32 */
                version: number;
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
    ai_agents_list: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Every AI agent */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_AgentResponse"];
                };
            };
            /** @description Missing `ai_agents.manage` (`permission_denied`) */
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
    ai_agents_create: {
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
                "application/json": components["schemas"]["AgentInput"];
            };
        };
        responses: {
            /** @description Agent created (`ai_agents.agent_created`) */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AgentResponse"];
                };
            };
            /** @description Missing `ai_agents.manage` (`permission_denied`) */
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
            /** @description Name missing or taken, unknown record type, tier or tool, or unreadable conditions (`ai_agents_invalid_agent`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    ai_agents_update: {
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
                "application/json": components["schemas"]["AgentInput"];
            };
        };
        responses: {
            /** @description Agent replaced (`ai_agents.agent_updated`) */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AgentResponse"];
                };
            };
            /** @description Missing `ai_agents.manage` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Agent not found (`ai_agents_agent_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Someone changed it in the meantime (`ai_agents_agent_changed`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Invalid agent (`ai_agents_invalid_agent`) */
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
    ai_agents_delete: {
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
            /** @description Agent removed (`ai_agents.agent_deleted`); its past runs stay */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Missing `ai_agents.manage` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Agent not found (`ai_agents_agent_not_found`) */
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
    ai_agents_copilot: {
        parameters: {
            query: {
                record_type: string;
                record_id: string;
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Whether the copilot can help with the record (`reason`: manual_mode, no_agent, ai_not_configured), the agents that apply and the last analysis */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_CopilotState"];
                };
            };
            /** @description Missing `ai_agents.use` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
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
    ai_agents_run: {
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
                "application/json": components["schemas"]["RunRequest"];
            };
        };
        responses: {
            /** @description The copilot analysed the record (`ai_agents.run_finished`): summary, suggested reply, missing information and next steps, with every step it took. A failed analysis comes back with `status: failed` and the reason */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_RunResponse"];
                };
            };
            /** @description Missing `ai_agents.use` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Record or agent not found (`record_not_found`, `ai_agents_agent_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The record is handled without AI or no agent applies (`ai_agents_copilot_unavailable`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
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
            /** @description AI is not set up (`ai_not_configured`) */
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
    ai_agents_run_get: {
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
            /** @description One copilot analysis with its steps */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_RunResponse"];
                };
            };
            /** @description Not found or the record is not readable (`ai_agents_run_not_found`) */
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
    ai_agents_tools: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Operations marked for AI that agents may use, with their effect; only read tools run in assisted mode */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_ToolInfo"];
                };
            };
            /** @description Missing `ai_agents.manage` (`permission_denied`) */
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
