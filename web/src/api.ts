// Small fetch wrapper for the KubeBound API. Every state-changing request
// sends the X-KubeBound-Request header (the server's CSRF check).

export class ApiError extends Error {
  status: number;
  fields?: Record<string, string>;

  constructor(status: number, message: string, fields?: Record<string, string>) {
    super(message);
    this.status = status;
    this.fields = fields;
  }
}

// A file or form is sent as it is (uploads); anything else as JSON.
type RawBody = FormData | Blob;

async function request<T>(method: string, path: string, body?: unknown, extraHeaders?: Record<string, string>): Promise<T> {
  const raw = body instanceof FormData || body instanceof Blob;
  const headers: Record<string, string> = { Accept: "application/json", ...extraHeaders };
  if (method !== "GET") headers["X-KubeBound-Request"] = "1";
  if (body !== undefined && !raw) headers["Content-Type"] = "application/json";

  const response = await fetch("/api/v1" + path, {
    method,
    headers,
    credentials: "same-origin",
    body: body === undefined ? undefined : raw ? (body as RawBody) : JSON.stringify(body),
  });

  if (response.status === 204) return undefined as T;
  const isJSON = response.headers.get("Content-Type")?.includes("application/json");
  const data = isJSON ? await response.json() : await response.text();
  if (!response.ok) {
    const message = typeof data === "object" && data?.message ? data.message : response.statusText;
    throw new ApiError(response.status, message, typeof data === "object" ? data.fields : undefined);
  }
  return data as T;
}

export const api = {
  get: <T>(path: string) => request<T>("GET", path),
  post: <T>(path: string, body?: unknown) => request<T>("POST", path, body ?? {}),
  put: <T>(path: string, body: unknown) => request<T>("PUT", path, body),
  delete: <T>(path: string) => request<T>("DELETE", path),
  /** POST a file or form as it is (multipart upload, a backup file); headers add to the usual ones. */
  upload: <T>(path: string, body: RawBody, headers?: Record<string, string>) => request<T>("POST", path, body, headers),
};

export function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
