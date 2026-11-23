export interface paths {
    "/api/v1/dependencies": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get: operations["dependencies_list"];
        put?: never;
        post: operations["dependencies_add"];
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/v1/dependencies/{dependency_id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        delete: operations["dependencies_remove"];
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
}
export type webhooks = Record<string, never>;
export interface components {
    schemas: {
        DependencyItem: {
            created_at: string;
            id: string;
            open: boolean;
            record_id: string;
            /** @example tickets.ticket */
            record_type: string;
            stage?: null | components["schemas"]["DependencyStage"];
            title?: string | null;
            visible: boolean;
        };
        DependencyStage: {
            id: string;
            /** @example open */
            kind: string;
            name: string;
        };
        DependencyOverview: {
            dependents: components["schemas"]["DependencyItem"][];
            depends_on: components["schemas"]["DependencyItem"][];
            open: number;
            record_id: string;
            record_type: string;
        };
        AddDependencyRequest: {
            depends_on_id: string;
            /** @example tickets.ticket */
            depends_on_type: string;
            record_id: string;
            /** @example tickets.ticket */
            record_type: string;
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
        Data_DependencyOverview: {
            data: {
                dependents: components["schemas"]["DependencyItem"][];
                depends_on: components["schemas"]["DependencyItem"][];
                open: number;
                record_id: string;
                record_type: string;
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
    dependencies_list: {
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
            /** @description Records this one depends on and records that depend on it, each with its current stage. `open` counts the dependencies not yet done or canceled; while it is above 0 the record cannot move to a done stage. Records you cannot read come with `visible: false` and no title */
            200: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_DependencyOverview"];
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
    dependencies_add: {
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
                "application/json": components["schemas"]["AddDependencyRequest"];
            };
        };
        responses: {
            /** @description The record now depends on the other one (`dependency.added`). Both must have stages. Adding the same pair again changes nothing */
            201: {
                headers: {
                    [name: string]: unknown;
                };
                content: {
                    "application/json": components["schemas"]["Data_DependencyOverview"];
                };
            };
            /** @description One of the records is not found, or you cannot edit the first or read the second (`record_not_found`) */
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
            /** @description The pair would form a cycle (`dependency_cycle`), a record has no stages (`dependency_not_staged`) or already has 50 dependencies (`too_many_dependencies`). `Idempotency-Key` already used with a different request (`idempotency_key_reused`) or longer than 255 characters (`validation_error`) */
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
    dependencies_remove: {
        parameters: {
            query?: never;
            header?: never;
            path: {
                /** @description Dependency id */
                dependency_id: string;
            };
            cookie?: never;
        };
        requestBody?: never;
        responses: {
            /** @description Dependency removed (`dependency.removed`) */
            204: {
                headers: {
                    [name: string]: unknown;
                };
                content?: never;
            };
            /** @description Dependency not found or you cannot edit its record (`dependency_not_found`) */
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
