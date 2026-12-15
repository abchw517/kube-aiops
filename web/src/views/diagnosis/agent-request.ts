import { ApiError } from "../../api/generated.ts";
export async function requestJSON<T>(url: string, signal: AbortSignal, body?: unknown): Promise<T> {
  const response = await fetch(
    url,
    body === undefined
      ? { signal }
      : {
          signal,
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        },
  );
  if (!response.ok) throw new ApiError(response.status, null);
  return response.json();
}
