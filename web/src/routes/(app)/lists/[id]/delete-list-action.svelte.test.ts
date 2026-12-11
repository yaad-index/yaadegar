import { describe, it, expect, vi, beforeEach } from 'vitest';
import { isRedirect } from '@sveltejs/kit';

// #510: ?/deleteList tells the three outcomes apart, because the page answers each
// one differently: a delete leaves the list's page, a refusal offers hiding, and
// anything else is a plain failure.

let deleted: string | undefined;
let status = 204;

vi.mock('$lib/server/api', () => ({
	backendClient: () => ({
		DELETE: async (_path: string, opts: { params: { path: { listId: string } } }) => {
			deleted = opts.params.path.listId;
			return {
				error: status === 204 ? undefined : { status },
				response: new Response(null, { status })
			};
		}
	}),
	backendPostRaw: async () => ({ error: undefined })
}));

vi.mock('$lib/server/markdown', () => ({ renderNote: (s: string) => s ?? '' }));

import { actions } from './+page.server';

function deleteList(): Promise<unknown> {
	const action = actions.deleteList as unknown as (e: {
		locals: { host: string; token: string };
		params: { id: string };
	}) => Promise<unknown>;
	return action({ locals: { host: 't.example', token: 'tok' }, params: { id: 'l1' } });
}

describe('?/deleteList (#510)', () => {
	beforeEach(() => {
		deleted = undefined;
		status = 204;
	});

	it('deletes the list and goes back to the lists', async () => {
		const thrown = await deleteList().then(
			() => undefined,
			(e: unknown) => e
		);
		expect(deleted).toBe('l1');
		expect(isRedirect(thrown)).toBe(true);
		expect(thrown).toMatchObject({ status: 303, location: '/lists' });
	});

	it('reports a refusal as its own outcome', async () => {
		status = 409;
		expect(await deleteList()).toMatchObject({ status: 409, data: { deleteListRefused: true } });
	});

	it('reports any other failure plainly', async () => {
		for (const s of [403, 404, 500]) {
			status = s;
			expect(await deleteList()).toMatchObject({
				status: 400,
				data: { deleteListError: 'Could not delete the list.' }
			});
		}
	});
});
