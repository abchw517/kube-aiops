export function unchanged(form: HTMLFormElement) {
	return Array.from(form.querySelectorAll("input,textarea")).every((el) =>
		el instanceof HTMLInputElement
			? el.checked === el.defaultChecked
			: el instanceof HTMLTextAreaElement && el.value === el.defaultValue,
	);
}

// A lost response is still the same user intent. Persist only the fingerprint and random key.
export function submission(scope: string) {
	let last = "",
		key = "";
	const slot = "rca.pending." + scope;
	return async <T>(input: string, send: (key: string) => Promise<T>) => {
		const hash = crypto.subtle
			? Array.from(
					new Uint8Array(
						await crypto.subtle.digest(
							"SHA-256",
							new TextEncoder().encode(input),
						),
					),
				).join(".")
			: "";
		if (last !== input) {
			last = input;
			key = Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) =>
				b.toString(16).padStart(2, "0"),
			).join("");
			try {
				const pending = JSON.parse(sessionStorage.getItem(slot) ?? "null");
				if (
					hash &&
					pending?.hash === hash &&
					pending.until > Date.now() &&
					/^[a-f0-9]{32}$/.test(pending.key)
				)
					key = pending.key;
				if (hash)
					sessionStorage.setItem(
						slot,
						JSON.stringify({ hash, key, until: Date.now() + 3600000 }),
					);
			} catch {
				/* memory fallback for restricted browsers */
			}
		}
		const result = await send(key);
		last = "";
		key = "";
		try {
			sessionStorage.removeItem(slot);
		} catch {
			/* session storage unavailable */
		}
		return result;
	};
}

export function bindReviewDraft(
	form: HTMLFormElement,
	choice: HTMLSelectElement,
) {
	const drafts = new Map<string, [string, string]>();
	const judgment = form.querySelector<HTMLTextAreaElement>("[name=judgment]");
	const reason = form.querySelector<HTMLTextAreaElement>("[name=reason]");
	if (!judgment || !reason) return;
	let current = choice.value;
	const key = () =>
		form.querySelector<HTMLInputElement>("[name=decision]:checked")?.value ??
		form.querySelector<HTMLSelectElement>("select[name=decision]")?.value;
	function switchDraft() {
		if (!judgment || !reason) return;
		choice.disabled = key() !== "confirm";
		const next = key() === "confirm" ? choice.value : "decision:" + key();
		if (next === current) return;
		drafts.set(current, [judgment.value, reason.value]);
		[judgment.value, reason.value] = drafts.get(next) ?? ["", ""];
		current = next;
	}
	form.addEventListener("change", switchDraft);
}

export const tabs = {
	overview: 3,
	evidence: 0,
	review: 1,
	quality: 2,
	history: 4,
} as const;

export function fresh(at: string, now = Date.now()) {
	const age = now - Date.parse(at);
	return age >= 0 && age <= 1800000;
}

export function singleFlight<T>(load: () => Promise<T>) {
	let pending: Promise<T> | undefined;
	return {
		get() {
			if (!pending) {
				const request = load().finally(() => {
					if (pending === request) pending = undefined;
				});
				pending = request;
			}
			return pending;
		},
		invalidate() {
			pending = undefined;
		},
	};
}

export function progressDelay(attempt: number, err: unknown) {
	const status = (err as { status?: number })?.status;
	if (status && status < 500 && status !== 429 && status !== 408) return 0;
	return attempt < 3 ? 1500 * 2 ** attempt : 0;
}
