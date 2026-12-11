import { describe, it, expect, vi, beforeEach } from 'vitest';

// #510: the ?/setActive action sends exactly the state the button asked for, and
// nothing else, so it cannot disturb the list's other settings.

let patched: Record<string, unknown> | undefined;
let patchError: unknown;

vi.mock('$lib/server/api', () => ({
	backendClient: () => ({
		PATCH: async (_path: string, opts: { body: Record<string, unknown> }) => {
			patched = opts.body;
			return { error: patchError };
		}
	}),
	backendPostRaw: async () => ({ error: undefined })
}));

vi.mock('$lib/server/markdown', () => ({ renderNote: (s: string) => s ?? '' }));

import { actions } from './+page.server';

async function setActive(value: string | undefined): Promise<unknown> {
	const fd = new FormData();
	if (value !== undefined) fd.append('active', value);
	const action = actions.setActive as unknown as (e: {
		request: { formData: () => Promise<FormData> };
		locals: { host: string; token: string };
		params: { id: string };
	}) => Promise<unknown>;
	return action({
		request: { formData: async () => fd },
		locals: { host: 't.example', token: 'tok' },
		params: { id: 'l1' }
	});
}

describe('?/setActive (#510)', () => {
	beforeEach(() => {
		patched = undefined;
		patchError = undefined;
	});

	it('hides', async () => {
		expect(await setActive('false')).toEqual({ activeSaved: false });
		expect(patched).toEqual({ active: false });
	});

	it('shows', async () => {
		expect(await setActive('true')).toEqual({ activeSaved: true });
		expect(patched).toEqual({ active: true });
	});

	it('sends nothing for a value that is not a state', async () => {
		for (const v of [undefined, '', 'on', 'TRUE']) {
			const res = (await setActive(v)) as { status: number };
			expect(res.status).toBe(400);
		}
		expect(patched).toBeUndefined();
	});

	it('names the change that failed', async () => {
		patchError = { status: 500 };
		const hide = (await setActive('false')) as { status: number; data: { activeError: string } };
		expect(hide.status).toBe(400);
		expect(hide.data.activeError).toBe('Could not hide the list.');
		const show = (await setActive('true')) as { data: { activeError: string } };
		expect(show.data.activeError).toBe('Could not show the list again.');
	});
});
