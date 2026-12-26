interface SwaggerRequest {
    url: string;
    credentials?: string;
    headers: Record<string, string>;
}
declare global {
    interface Window {
        SwaggerUIBundle?: (options: Record<string, unknown>) => void;
    }
}

const root = document.getElementById("swagger-ui");
const csrf = document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content ?? "";

if (root && window.SwaggerUIBundle) {
    window.SwaggerUIBundle({
        url: root.dataset.spec,
        domNode: root,
        deepLinking: true,
        validatorUrl: null,
        displayRequestDuration: true,
        persistAuthorization: false,
        docExpansion: "list",
        defaultModelsExpandDepth: 1,
        requestInterceptor: (req: SwaggerRequest) => {
            if (new URL(req.url, location.href).origin === location.origin) {
                req.credentials = "same-origin";
                if (csrf) req.headers["X-CSRF-Token"] = csrf;
            }
            return req;
        },
    });
}

export {};
