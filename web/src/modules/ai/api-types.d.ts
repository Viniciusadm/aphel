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
    "/api/v1/ai-knowledge/attention": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** @description What deserves a look (permission `ai_knowledge.teach`): repeated rules, rules not used in 30 days, rules whose agent or service no longer exists, too many general rules, and what agents handed to the team in the last 30 days, on records the person can read. */
        get: operations["ai_knowledge_attention"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-knowledge/changes": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** @description What changed in the rules, the newest first, of every rule or of `rule_id` (permission `ai_knowledge.teach`). `can_undo` marks the latest change of each rule. */
        get: operations["ai_knowledge_changes"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-knowledge/changes/{id}/undo": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["ai_knowledge_undo"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-knowledge/disagreements": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** @description Asks the AI for the pairs of rules that cannot be followed together (permission `ai_knowledge.teach`). */
        post: operations["ai_knowledge_disagreements"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-knowledge/items": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** @description Everything else the AI knows, kept where it belongs and opened by `path` (permission `ai_knowledge.teach`): the instructions of fields and agents, the services, the published procedures and the approved examples the person can see. */
        get: operations["ai_knowledge_items"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-knowledge/procedures": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** @description Writes and publishes a procedure in the knowledge base (permission `ai_knowledge.teach`), on behalf of the person even without permission to publish articles. */
        post: operations["ai_knowledge_procedure_publish"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-knowledge/propose": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** @description Turns what a person wrote into something the AI can use (permission `ai_knowledge.teach`): a rule and where it applies, a procedure, or a sign that a new service is needed, with the rules that already say the same or the opposite. Nothing is saved. The record and `about` only help the AI understand what the person means. */
        post: operations["ai_knowledge_propose"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-knowledge/records/{record_type}/{record_id}/uses": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** @description The rules, procedures, services and examples the AI used on a record the person can read (permission `ai_knowledge.teach`). */
        get: operations["ai_knowledge_record_uses"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-knowledge/rules": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** @description Every rule people taught the AI, the newest first (permission `ai_knowledge.teach`). */
        get: operations["ai_knowledge_rules_list"];
        put?: never;
        /** @description Teaches the AI a rule, in effect from the next decision (permission `ai_knowledge.teach`). `scope_kind` `all` applies to every AI task and needs `confirmed: true`. `record_type` and `record_id` tell which record it was taught from. Administrators are notified (`ai_knowledge.rule_changed`). */
        post: operations["ai_knowledge_rules_create"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-knowledge/rules/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put: operations["ai_knowledge_rules_update"];
        post?: never;
        delete: operations["ai_knowledge_rules_remove"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-knowledge/scopes": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** @description Where a rule can apply (permission `ai_knowledge.teach`): all AI, one agent, one service or one AI task, with the choices of each kind. */
        get: operations["ai_knowledge_scopes"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai-knowledge/trial": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** @description Shows what the AI would use and decide for a message, as if it filled a new record of `record_type` (permission `ai_knowledge.teach` and reading that kind of record). Nothing is created, changed or sent. */
        post: operations["ai_knowledge_trial"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai/calls": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_calls"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai/compose": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["ai_compose"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai/next-actions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["ai_next_actions"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai/profiles": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_profiles_list"];
        put?: never;
        post: operations["ai_profiles_create"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai/profiles/{profile_id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        delete: operations["ai_profiles_delete"];
        options?: never;
        head?: never;
        patch: operations["ai_profiles_update"];
        trace?: never;
    };
    "/api/v1/ai/profiles/{profile_id}/test": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["ai_profiles_test"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai/provider-presets": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_provider_presets"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai/query": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["ai_query"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai/routing": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_routing_get"];
        put: operations["ai_routing_replace"];
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai/status": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["ai_status"];
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/ai/summary": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post: operations["ai_summary"];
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
        CopilotCheck: {
            /** @example Segunda via de boleto */
            detail?: string | null;
            /** @example service */
            key: string;
            ok: boolean;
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
            checks: components["schemas"]["CopilotCheck"][];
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
            record_id?: string | null;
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
            input_text?: string | null;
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
        KnowledgeTrial: {
            decisions: components["schemas"]["FillPreview"][];
            found: components["schemas"]["TrialItem"][];
            rules: components["schemas"]["TrialRule"][];
        };
        TrialRule: {
            id: string;
            scope_label: string;
            text: string;
        };
        TrialItem: {
            id: string;
            kind: string;
            path?: string | null;
            text: string;
            title: string;
        };
        FillPreview: {
            /** Format: int32 */
            confidence: number;
            field: string;
            label: string;
            rationale?: string | null;
            sure: boolean;
            value_label?: string | null;
        };
        RulePair: {
            first: components["schemas"]["RelatedRule"];
            reason: string;
            second: components["schemas"]["RelatedRule"];
        };
        RelatedRule: {
            id: string;
            reason?: string | null;
            scope_label: string;
            text: string;
        };
        KnowledgeAttention: {
            gaps: components["schemas"]["AttentionGap"][];
            general_rules_full: boolean;
            repeated: components["schemas"]["AttentionRule"][];
            unused: components["schemas"]["AttentionRule"][];
            without_place: components["schemas"]["AttentionRule"][];
        };
        AttentionRule: {
            id: string;
            other_id?: string | null;
            other_text?: string | null;
            scope_label: string;
            text: string;
        };
        AttentionGap: {
            agent: string;
            /** Format: date-time */
            at: string;
            record_id: string;
            record_type: string;
            text: string;
        };
        ProposeResponse: {
            body: string;
            contradictions: components["schemas"]["RelatedRule"][];
            duplicates: components["schemas"]["RelatedRule"][];
            /** @example rule */
            kind: string;
            message: string;
            scope_id?: string | null;
            scope_kind: string;
            scope_label: string;
            summary: string;
            text: string;
            title: string;
        };
        KnowledgeUseResponse: {
            id: string;
            /** @example rule */
            kind: string;
            /** Format: date-time */
            last_used_at: string;
            path?: string | null;
            task?: string | null;
            /** Format: int32 */
            times: number;
            title: string;
        };
        KnowledgeItemResponse: {
            id: string;
            /** @example procedure */
            kind: string;
            /** @example article */
            origin: string;
            path?: string | null;
            scope?: string | null;
            text: string;
            title: string;
            /** Format: date-time */
            updated_at?: string | null;
        };
        RuleChangeResponse: {
            /** @example created */
            action: string;
            after?: null | components["schemas"]["RuleSnapshotResponse"];
            before?: null | components["schemas"]["RuleSnapshotResponse"];
            can_undo: boolean;
            changed_by_name?: string | null;
            /** Format: date-time */
            created_at: string;
            id: string;
            rule_id: string;
        };
        RuleSnapshotResponse: {
            scope_label: string;
            text: string;
        };
        KnowledgeScopeResponse: {
            /** @example agent */
            kind: string;
            /** @example Agente */
            label: string;
            targets: components["schemas"]["KnowledgeTargetResponse"][];
        };
        KnowledgeTargetResponse: {
            id: string;
            label: string;
        };
        KnowledgeRuleResponse: {
            /** Format: date-time */
            created_at: string;
            created_by?: string | null;
            created_by_name?: string | null;
            from_package: boolean;
            id: string;
            /** Format: date-time */
            last_used_at?: string | null;
            scope_id?: string | null;
            /** @example all */
            scope_kind: string;
            /** @example Toda a IA */
            scope_label: string;
            scope_missing: boolean;
            source_record_id?: string | null;
            source_record_type?: string | null;
            text: string;
            /** Format: date-time */
            updated_at: string;
            updated_by_name?: string | null;
            /** Format: int64 */
            used_count: number;
        };
        Data_AiSummary: {
            data: {
                model: string;
                provider: string;
                sources: components["schemas"]["AiSource"][];
                text: string;
            };
        };
        AiSource: {
            label?: string | null;
            record_id: string;
            /** @example notes.note */
            record_type: string;
        };
        AiSummary: {
            model: string;
            provider: string;
            sources: components["schemas"]["AiSource"][];
            text: string;
        };
        Data_AiStatus: {
            data: {
                configured: boolean;
                /** Format: int32 */
                daily_limit: number;
                providers: components["schemas"]["AiStatusProvider"][];
                /** Format: int32 */
                remaining_today: number;
                send_personal_data: boolean;
                tasks: components["schemas"]["AiTaskStatus"][];
                /** Format: int32 */
                used_today: number;
                /** Format: int32 */
                user_hourly_limit: number;
            };
        };
        AiTaskStatus: {
            enabled: boolean;
            /** @example ai.summary */
            key: string;
            /**
             * @example {
             *       "en": "Record summary",
             *       "pt-BR": "Resumo do registro"
             *     }
             */
            labels: {
                [key: string]: string;
            };
            routed: boolean;
        };
        AiStatusProvider: {
            /** @example https://api.deepseek.com */
            base_url: string;
            /** @example DeepSeek */
            name: string;
        };
        AiStatus: {
            configured: boolean;
            /** Format: int32 */
            daily_limit: number;
            providers: components["schemas"]["AiStatusProvider"][];
            /** Format: int32 */
            remaining_today: number;
            send_personal_data: boolean;
            tasks: components["schemas"]["AiTaskStatus"][];
            /** Format: int32 */
            used_today: number;
            /** Format: int32 */
            user_hourly_limit: number;
        };
        ReplaceAiRoutingRequest: {
            routes: components["schemas"]["AiRouteBody"][];
        };
        AiRouteBody: {
            enabled?: boolean;
            model_ids: string[];
            /** @example tier:fast */
            target: string;
        };
        Data_AiRouting: {
            data: {
                tasks: components["schemas"]["AiTaskInfo"][];
                tiers: components["schemas"]["AiRouteBody"][];
            };
        };
        AiTaskInfo: {
            enabled: boolean;
            /** @example ai.summary */
            key: string;
            /**
             * @example {
             *       "en": "Record summary",
             *       "pt-BR": "Resumo do registro"
             *     }
             */
            labels: {
                [key: string]: string;
            };
            model_ids: string[];
            /** @example strong */
            tier: string;
        };
        AiRouting: {
            tasks: components["schemas"]["AiTaskInfo"][];
            tiers: components["schemas"]["AiRouteBody"][];
        };
        Data_AiQueryResult: {
            data: {
                explanation: string;
                filter: Record<string, never>;
                model: string;
                provider: string;
                /** Format: int64 */
                total: number;
            };
        };
        AiQueryResult: {
            explanation: string;
            filter: Record<string, never>;
            model: string;
            provider: string;
            /** Format: int64 */
            total: number;
        };
        AiQueryRequest: {
            /** @example open deals above 10k with no activity in the last 30 days */
            question: string;
            /** @example deals.deal */
            record_type: string;
        };
        Data_Vec_AiProviderPreset: {
            data: {
                /** @example https://api.anthropic.com */
                base_url: string;
                /** @example anthropic */
                key: string;
                /** @example https://console.anthropic.com/settings/keys */
                key_url?: string | null;
                label: Record<string, never>;
                models: components["schemas"]["AiModelBody"][];
                /** @example Anthropic (Claude) */
                name: string;
                /** @example acme_ai */
                plugin?: string | null;
                /** @example anthropic */
                protocol: string;
                requires_key: boolean;
            }[];
        };
        AiModelBody: {
            /** @example 0.003 */
            audio_minute_price?: string | null;
            /**
             * @example [
             *       "chat",
             *       "tools",
             *       "structured"
             *     ]
             */
            capabilities: string[];
            /** @example 0.27 */
            input_price?: string | null;
            label?: string | null;
            /** @example deepseek-v4-flash */
            model: string;
            /** @example 1.10 */
            output_price?: string | null;
        };
        Data_AiProfileTestResult: {
            data: {
                code: string;
                message: string;
                ok: boolean;
            };
        };
        AiProfileTestResult: {
            code: string;
            message: string;
            ok: boolean;
        };
        TestAiProfileRequest: {
            model_id?: string | null;
        };
        Data_AiProfileResponse: {
            data: {
                api_key_configured: boolean;
                /** @example https://api.deepseek.com */
                base_url: string;
                created_at: string;
                id: string;
                is_active: boolean;
                models: components["schemas"]["AiModelBody"][];
                /** @example DeepSeek */
                name: string;
                /** @example openai_compatible */
                protocol: string;
                updated_at: string;
            };
        };
        AiProfileResponse: {
            api_key_configured: boolean;
            /** @example https://api.deepseek.com */
            base_url: string;
            created_at: string;
            id: string;
            is_active: boolean;
            models: components["schemas"]["AiModelBody"][];
            /** @example DeepSeek */
            name: string;
            /** @example openai_compatible */
            protocol: string;
            updated_at: string;
        };
        SaveAiProfileRequest: {
            /** @example sk-... */
            api_key?: string | null;
            base_url?: string | null;
            is_active?: boolean | null;
            models?: components["schemas"]["AiModelBody"][] | null;
            name?: string | null;
            /** @example openai_compatible */
            protocol?: string | null;
        };
        Data_Vec_AiProfileResponse: {
            data: {
                api_key_configured: boolean;
                /** @example https://api.deepseek.com */
                base_url: string;
                created_at: string;
                id: string;
                is_active: boolean;
                models: components["schemas"]["AiModelBody"][];
                /** @example DeepSeek */
                name: string;
                /** @example openai_compatible */
                protocol: string;
                updated_at: string;
            }[];
        };
        Data_AiNextActions: {
            data: {
                model: string;
                provider: string;
                sources: components["schemas"]["AiSource"][];
                suggestions: components["schemas"]["AiActionSuggestion"][];
            };
        };
        AiActionSuggestion: {
            /** Format: int32 */
            due_in_days: number;
            reason: string;
            /** @example Call to confirm the meeting */
            title: string;
        };
        AiNextActions: {
            model: string;
            provider: string;
            sources: components["schemas"]["AiSource"][];
            suggestions: components["schemas"]["AiActionSuggestion"][];
        };
        AiRecordRequest: {
            record_id: string;
            /** @example people.person */
            record_type: string;
        };
        Data_AiComposition: {
            data: {
                model: string;
                provider: string;
                sources: components["schemas"]["AiSource"][];
                text: string;
            };
        };
        AiComposition: {
            model: string;
            provider: string;
            sources: components["schemas"]["AiSource"][];
            text: string;
        };
        AiComposeRequest: {
            context: components["schemas"]["AiComposeContext"];
            draft?: string | null;
            /** @example Make it more formal */
            instruction: string;
            record_id?: string | null;
            record_type?: string | null;
        };
        /** @enum {string} */
        AiComposeContext: "note" | "email" | "message";
        AiCallList: {
            data: components["schemas"]["AiCall"][];
            meta: components["schemas"]["AiCallListMeta"];
        };
        AiCallListMeta: {
            /** Format: int32 */
            daily_limit: number;
            last_30_days: components["schemas"]["AiUsageTotals"];
            /** Format: int32 */
            page: number;
            /** Format: int32 */
            per_page: number;
            /** Format: int64 */
            total: number;
            /** Format: int32 */
            used_today: number;
        };
        AiUsageTotals: {
            /** Format: int64 */
            calls: number;
            /** @example 1.25 */
            cost_usd: string;
            /** Format: int64 */
            errors: number;
            /** Format: int64 */
            input_tokens: number;
            /** Format: int64 */
            output_tokens: number;
        };
        AiCall: {
            /** Format: int32 */
            attempt: number;
            correlation_id?: string | null;
            /** @example 0.000412 */
            cost_usd?: string | null;
            created_at: string;
            /** Format: int32 */
            duration_ms: number;
            error_code?: string | null;
            id: string;
            /** Format: int32 */
            input_tokens?: number | null;
            model: string;
            /** Format: int32 */
            output_tokens?: number | null;
            provider: string;
            record_id?: string | null;
            record_type?: string | null;
            /** @example success */
            status: string;
            /** @example ai.summary */
            task: string;
            user_id?: string | null;
        };
        Data_KnowledgeTrial: {
            data: {
                decisions: components["schemas"]["FillPreview"][];
                found: components["schemas"]["TrialItem"][];
                rules: components["schemas"]["TrialRule"][];
            };
        };
        KnowledgeTrialInput: {
            record_type: string;
            text: string;
        };
        Data_Vec_KnowledgeScopeResponse: {
            data: {
                /** @example agent */
                kind: string;
                /** @example Agente */
                label: string;
                targets: components["schemas"]["KnowledgeTargetResponse"][];
            }[];
        };
        Data_KnowledgeRuleResponse: {
            data: {
                /** Format: date-time */
                created_at: string;
                created_by?: string | null;
                created_by_name?: string | null;
                from_package: boolean;
                id: string;
                /** Format: date-time */
                last_used_at?: string | null;
                scope_id?: string | null;
                /** @example all */
                scope_kind: string;
                /** @example Toda a IA */
                scope_label: string;
                scope_missing: boolean;
                source_record_id?: string | null;
                source_record_type?: string | null;
                text: string;
                /** Format: date-time */
                updated_at: string;
                updated_by_name?: string | null;
                /** Format: int64 */
                used_count: number;
            };
        };
        KnowledgeRuleInput: {
            confirmed?: boolean;
            record_id?: string | null;
            record_type?: string | null;
            scope_id?: string | null;
            /** @example all */
            scope_kind: string;
            /** @example Não prometa prazo ao cliente */
            text: string;
        };
        Data_Vec_KnowledgeRuleResponse: {
            data: {
                /** Format: date-time */
                created_at: string;
                created_by?: string | null;
                created_by_name?: string | null;
                from_package: boolean;
                id: string;
                /** Format: date-time */
                last_used_at?: string | null;
                scope_id?: string | null;
                /** @example all */
                scope_kind: string;
                /** @example Toda a IA */
                scope_label: string;
                scope_missing: boolean;
                source_record_id?: string | null;
                source_record_type?: string | null;
                text: string;
                /** Format: date-time */
                updated_at: string;
                updated_by_name?: string | null;
                /** Format: int64 */
                used_count: number;
            }[];
        };
        Data_Vec_KnowledgeUseResponse: {
            data: {
                id: string;
                /** @example rule */
                kind: string;
                /** Format: date-time */
                last_used_at: string;
                path?: string | null;
                task?: string | null;
                /** Format: int32 */
                times: number;
                title: string;
            }[];
        };
        Data_ProposeResponse: {
            data: {
                body: string;
                contradictions: components["schemas"]["RelatedRule"][];
                duplicates: components["schemas"]["RelatedRule"][];
                /** @example rule */
                kind: string;
                message: string;
                scope_id?: string | null;
                scope_kind: string;
                scope_label: string;
                summary: string;
                text: string;
                title: string;
            };
        };
        ProposeInput: {
            about?: string | null;
            record_id?: string | null;
            record_type?: string | null;
            /** @example Folha só pode ir para o e-mail do responsável */
            text: string;
        };
        Data_ProcedureResponse: {
            data: {
                id: string;
                path: string;
            };
        };
        ProcedureResponse: {
            id: string;
            path: string;
        };
        ProcedureInput: {
            body: string;
            summary?: string;
            title: string;
        };
        Data_Vec_KnowledgeItemResponse: {
            data: {
                id: string;
                /** @example procedure */
                kind: string;
                /** @example article */
                origin: string;
                path?: string | null;
                scope?: string | null;
                text: string;
                title: string;
                /** Format: date-time */
                updated_at?: string | null;
            }[];
        };
        Data_Vec_RulePair: {
            data: {
                first: components["schemas"]["RelatedRule"];
                reason: string;
                second: components["schemas"]["RelatedRule"];
            }[];
        };
        Data_Vec_RuleChangeResponse: {
            data: {
                /** @example created */
                action: string;
                after?: null | components["schemas"]["RuleSnapshotResponse"];
                before?: null | components["schemas"]["RuleSnapshotResponse"];
                can_undo: boolean;
                changed_by_name?: string | null;
                /** Format: date-time */
                created_at: string;
                id: string;
                rule_id: string;
            }[];
        };
        Data_KnowledgeAttention: {
            data: {
                gaps: components["schemas"]["AttentionGap"][];
                general_rules_full: boolean;
                repeated: components["schemas"]["AttentionRule"][];
                unused: components["schemas"]["AttentionRule"][];
                without_place: components["schemas"]["AttentionRule"][];
            };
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
                input_text?: string | null;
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
                record_id?: string | null;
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
                record_id?: string | null;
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
                input_text?: string | null;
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
                checks: components["schemas"]["CopilotCheck"][];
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
            /** @description Review queue: values the AI was not sure about, newest first, on records the person can read, each with `input_text`, the text the AI read. Record types that review these values in a screen of their own (trait `ai_fields.own_review`, such as received messages in the triage) are left out */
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
    ai_knowledge_attention: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description What deserves a look */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_KnowledgeAttention"];
                };
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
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
    ai_knowledge_changes: {
        parameters: {
            query?: {
                rule_id?: string | null;
                limit?: number | null;
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Changes */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_RuleChangeResponse"];
                };
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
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
    ai_knowledge_undo: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                /** @description Change id */
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description The rule is back to what it was before that change (`ai_knowledge.rule_changed`) */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Unknown change (`ai_knowledge_change_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The rule changed after it (`ai_knowledge_changed_since`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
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
    ai_knowledge_disagreements: {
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
            /** @description Pairs of rules */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_RulePair"];
                };
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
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
    ai_knowledge_items: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Items of every source */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_KnowledgeItemResponse"];
                };
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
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
    ai_knowledge_procedure_publish: {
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
                "application/json": components["schemas"]["ProcedureInput"];
            };
        };
        responses: {
            /** @description Procedure published */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_ProcedureResponse"];
                };
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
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
            /** @description Title or body missing, or no knowledge base (`ai_knowledge_invalid_rule`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    ai_knowledge_propose: {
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
                "application/json": components["schemas"]["ProposeInput"];
            };
        };
        responses: {
            /** @description The proposal */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_ProposeResponse"];
                };
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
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
            /** @description Empty or too long (`ai_knowledge_invalid_rule`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    ai_knowledge_record_uses: {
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
            /** @description What the AI used */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_KnowledgeUseResponse"];
                };
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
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
    ai_knowledge_rules_list: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Rules */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_KnowledgeRuleResponse"];
                };
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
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
    ai_knowledge_rules_create: {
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
                "application/json": components["schemas"]["KnowledgeRuleInput"];
            };
        };
        responses: {
            /** @description Rule taught */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_KnowledgeRuleResponse"];
                };
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The rule applies to all AI and was not confirmed (`ai_knowledge_confirm_scope`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Text too short or too long, or unknown scope (`ai_knowledge_invalid_rule`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    ai_knowledge_rules_update: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                /** @description Rule id */
                id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["KnowledgeRuleInput"];
            };
        };
        responses: {
            /** @description Rule changed (`ai_knowledge.rule_changed`) */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_KnowledgeRuleResponse"];
                };
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Unknown rule (`ai_knowledge_rule_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description The rule applies to all AI and was not confirmed (`ai_knowledge_confirm_scope`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Invalid rule (`ai_knowledge_invalid_rule`) */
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
    ai_knowledge_rules_remove: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                /** @description Rule id */
                id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Rule removed (`ai_knowledge.rule_changed`); it can be undone */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Unknown rule (`ai_knowledge_rule_not_found`) */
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
    ai_knowledge_scopes: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Kinds of scope and their choices */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_KnowledgeScopeResponse"];
                };
            };
            /** @description Missing `ai_knowledge.teach` (`permission_denied`) */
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
    ai_knowledge_trial: {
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
                "application/json": components["schemas"]["KnowledgeTrialInput"];
            };
        };
        responses: {
            /** @description What the AI would use and decide */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_KnowledgeTrial"];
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
            /** @description Empty or too long (`ai_knowledge_invalid_rule`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
            /** @description AI is not set up (`ai_fields_not_configured`) */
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
    ai_calls: {
        parameters: {
            query?: {
                /** @description Task key, such as ai.summary or ai_fields.classify */
                task?: string;
                /** @description success or error */
                status?: string;
                /** @description Page (from 1) */
                page?: number;
                /** @description Items per page (1 to 100, default 25) */
                per_page?: number;
            };
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Log of AI calls, newest first: who, task, provider, model, status, tokens, cost in USD (from the model prices), duration, error code, related record and correlation. One row per attempt: a fallback to the next routed model adds a row with a higher `attempt`. Prompts and answers are kept only when keep_prompts_days is set. `meta` adds today's usage, the daily limit and totals of the last 30 days */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["AiCallList"];
                };
            };
            /** @description Missing `ai.view_usage` (`permission_denied`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Invalid task, status or pagination (`ai_invalid_calls_query`) */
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
    ai_compose: {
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
                "application/json": components["schemas"]["AiComposeRequest"];
            };
        };
        responses: {
            /** @description Suggested text for a note, e-mail or message following the instruction (rewrite, summarize, change tone, reply…). With `record_type` + `record_id` the record (without sensitive fields) goes as context. Nothing is saved */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AiComposition"];
                };
            };
            /** @description Missing `ai.use` (`permission_denied`) or task turned off (`ai_task_disabled`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Record not found or not visible (`ai_record_not_found`) */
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
            /** @description Invalid body (`ai_invalid_instruction` with `details.fields`, `invalid_json`), unsupported record type (`ai_unsupported_record_type`) or the model declined (`ai_refused`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
            422: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description `ai_limit_reached`, `ai_user_limit_reached` or `ai_provider_rate_limited` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description `ai_not_configured`, `ai_provider_error`, `ai_provider_auth_failed`, `ai_provider_timeout` or `ai_empty_response` */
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
    ai_next_actions: {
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
                "application/json": components["schemas"]["AiRecordRequest"];
            };
        };
        responses: {
            /** @description Up to 5 suggested next actions (`title`, `due_in_days`, `reason`). Nothing is created: the client turns a suggestion into a task only when the user asks, through `POST /api/v1/tasks` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AiNextActions"];
                };
            };
            /** @description Missing `ai.use` or read access (`permission_denied`), or task turned off (`ai_task_disabled`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Record not found or not visible (`ai_record_not_found`) */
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
            /** @description Unsupported record type (`ai_unsupported_record_type`) or the model declined (`ai_refused`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
            422: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description `ai_limit_reached`, `ai_user_limit_reached` or `ai_provider_rate_limited` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description `ai_not_configured`, `ai_provider_error`, `ai_provider_auth_failed`, `ai_provider_timeout`, `ai_empty_response` or `ai_invalid_response` (the answer was not the expected JSON) */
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
    ai_profiles_list: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description AI providers with their models and prices (USD per million tokens, per audio minute). Keys are never returned, only `api_key_configured`. Needs `settings.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_AiProfileResponse"];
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
    ai_profiles_create: {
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
                "application/json": components["schemas"]["SaveAiProfileRequest"];
            };
        };
        responses: {
            /** @description Provider created (`ai_profile.created`). `protocol` is `anthropic` (Claude), `openai_compatible` (OpenAI, DeepSeek, Ollama...) or `plugin:<key>` for a provider a plugin calls itself (see `GET /ai/provider-presets`). The key is stored encrypted. Each model lists its capabilities: chat, tools, structured (native JSON Schema output), files (reads PDF and images sent in the messages), embeddings, transcription */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AiProfileResponse"];
                };
            };
            /** @description Another provider has this name (`ai_profile_name_taken`). The first request with this `Idempotency-Key` is still being processed (`idempotency_key_in_progress`) */
            409: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Invalid fields (`validation_error`) or too many providers (`too_many_ai_profiles`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    ai_profiles_delete: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                /** @description Provider id */
                profile_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Provider, its key and models removed (`ai_profile.deleted`); routes that used its models skip them */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Provider not found (`ai_profile_not_found`) */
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
    ai_profiles_update: {
        parameters: {
            query?: never;
            header?: {
                /** @description `updated_at` as read */
                "If-Match"?: string | null;
            };
            path: {
                /** @description Provider id */
                profile_id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["SaveAiProfileRequest"];
            };
        };
        responses: {
            /** @description Provider updated (`ai_profile.updated`); omitted properties stay; `models` replaces the list (models keep their id by name); an empty `api_key` removes the key */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AiProfileResponse"];
                };
            };
            /** @description Provider not found (`ai_profile_not_found`) */
            404: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Name taken (`ai_profile_name_taken`) or changed since (`version_conflict`) */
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
    ai_profiles_test: {
        parameters: {
            query?: never;
            header?: {
                /** @description Up to 255 printable ASCII characters. The same key with the same request (method, path and body) within 24 hours answers the stored response with the same status and body plus `Idempotent-Replayed: true`. Scoped to the credential (session cookie or API token); ignored without a credential. 5xx and 429 responses are not stored */
                "Idempotency-Key"?: string;
            };
            path: {
                /** @description Provider id */
                profile_id: string;
            };
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["TestAiProfileRequest"];
            };
        };
        responses: {
            /** @description Result of a tiny request to one model of the provider (the first one when `model_id` is omitted); never counted in the usage limits */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AiProfileTestResult"];
                };
            };
            /** @description Provider not found (`ai_profile_not_found`) */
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
    ai_provider_presets: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Ready-made AI providers contributed by plugins to `ai.provider`: name, protocol (`anthropic`, `openai_compatible` or `plugin:<key>` for a provider the plugin calls itself), address, where to get a key and suggested models with capabilities and prices. Creating a provider from a preset is a normal `POST /ai/profiles` with these values. Needs `settings.manage` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_Vec_AiProviderPreset"];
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
    ai_query: {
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
                "application/json": components["schemas"]["AiQueryRequest"];
            };
        };
        responses: {
            /** @description A filter AST (the same format as `filter` in the record lists) generated from the question, validated against the field registry and executed read-only to count matches, plus a short explanation. The AI never produces SQL and nothing runs besides the validated filter; the client shows the filter and applies it only when the user confirms. The provider receives the question and the filterable non-sensitive field definitions (key, label, type, options), never record data */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AiQueryResult"];
                };
            };
            /** @description Missing `ai.use` or read access to the record type (`permission_denied`), or task turned off (`ai_task_disabled`) */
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
            /** @description Invalid body (`ai_query_invalid` with `details.fields`), no usable fields (`ai_query_no_fields`), the question cannot be a filter (`ai_query_unanswerable`, with the AI's reason) or the AI produced an invalid filter twice (`ai_query_invalid`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
            422: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description `ai_limit_reached`, `ai_user_limit_reached` or `ai_provider_rate_limited` */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description `ai_not_configured`, `ai_provider_error`, `ai_provider_auth_failed`, `ai_provider_timeout` or `ai_empty_response` */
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
    ai_routing_get: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Ordered models of each tier (fast, strong, long_context, embedding, transcription) and every known task with its default tier, whether it is on and its own models (empty = follow the tier). The first model that answers wins; the next ones are fallbacks */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AiRouting"];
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
    ai_routing_replace: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody: {
            content: {
                "application/json": components["schemas"]["ReplaceAiRoutingRequest"];
            };
        };
        responses: {
            /** @description Routing replaced (`ai_routing.updated`). Targets are `tier:<tier>` or `task:<task key>`; a task with `enabled: false` is refused with `ai_task_disabled` */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AiRouting"];
                };
            };
            /** @description Unknown target or model, or a model without the capability of its tier (`validation_error`) */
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
    ai_status: {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Whether AI is set up, which tasks are on and routed to a model, the daily limit and today's usage */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AiStatus"];
                };
            };
            /** @description Missing `ai.use` and `ai.view_usage` (`permission_denied`) */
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
    ai_summary: {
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
                "application/json": components["schemas"]["AiRecordRequest"];
            };
        };
        responses: {
            /** @description Summary of a contact, company or deal written by the configured provider from data the user can read (sensitive fields never leave), with the records used as sources */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_AiSummary"];
                };
            };
            /** @description Missing `ai.use` or read access (`permission_denied`), or task turned off (`ai_task_disabled`) */
            403: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Record not found or not visible (`ai_record_not_found`) */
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
            /** @description Unsupported record type (`ai_unsupported_record_type`) or the model declined (`ai_refused`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
            422: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Organization daily limit (`ai_limit_reached`), user hourly limit (`ai_user_limit_reached`) or provider rate limit (`ai_provider_rate_limited`) */
            429: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["ErrorEnvelope"];
                };
            };
            /** @description Provider not configured (`ai_not_configured`) or failed (`ai_provider_error`, `ai_provider_auth_failed`, `ai_provider_timeout`, `ai_empty_response`) */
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
}
