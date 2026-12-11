import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen } from '@testing-library/svelte';
import { page } from '$app/state';
import Page from './+page.svelte';
import type { PageData, ActionData } from './$types';

// #510: the Delete list card. A refusal (the list still has items) offers hiding
// right where it lands, and the delete asks first through enhance's cancel(), not
// through preventDefault: enhance submits from its own listener whatever the event's
// defaultPrevented says, so the submit callback is what this captures and drives.

type Submit = (input: { cancel: () => void }) => unknown;
const submits = new Map<string, Submit>();

vi.mock('$app/forms', () => ({
	enhance: (form: HTMLFormElement, submit?: Submit) => {
		if (submit) submits.set(form.getAttribute('action') ?? '', submit);
		return { destroy() {} };
	},
	applyAction: async () => {},
	deserialize: (s: string) => JSON.parse(s)
}));

const listData = (active: boolean): PageData =>
	({
		list: {
			id: 'l1',
			title: 'Birthday',
			description: '',
			thank_you_template: '',
			allow_cobuy: true,
			reserver_tier: null,
			visibility: 'private',
			share_slug: 'abc123',
			active
		},
		items: [],
		registrationEnabled: false,
		noteHtml: {},
		descriptionHtml: '',
		addForm: { id: 'add', valid: true, posted: false, errors: {}, data: {} }
		// eslint-disable-next-line @typescript-eslint/no-explicit-any
	}) as any;

const renderTab = (active: boolean, form: ActionData = null) =>
	render(Page, { props: { data: listData(active), form } });

const deleteCard = () =>
	(document.querySelector('form[action="?/deleteList"]') as HTMLFormElement).closest(
		'section'
	) as HTMLElement;

describe('delete the list (#510)', () => {
	beforeEach(() => {
		submits.clear();
		page.url = new URL('http://test.local/lists/l1?tab=settings') as typeof page.url;
	});
	afterEach(() => vi.unstubAllGlobals());

	it('says when a list can be deleted, and points at hiding', () => {
		renderTab(true);
		expect(screen.getByRole('button', { name: 'Delete list' })).toBeInTheDocument();
		expect(deleteCard()).toHaveTextContent('only when it has no items, archived ones included');
		expect(deleteCard()).toHaveTextContent('hide it instead');
	});

	it.each([
		[false, true],
		[true, false]
	])('confirm answered %s → cancelled: %s', (answer, cancelled) => {
		const confirm = vi.fn().mockReturnValue(answer);
		vi.stubGlobal('confirm', confirm);
		renderTab(true);
		const cancel = vi.fn();
		submits.get('?/deleteList')!({ cancel });
		expect(confirm).toHaveBeenCalledWith(expect.stringContaining('Birthday'));
		expect(cancel).toHaveBeenCalledTimes(cancelled ? 1 : 0);
	});

	it('offers to hide a refused list right there', () => {
		renderTab(true, { deleteListRefused: true } as ActionData);
		expect(screen.getByRole('alert')).toHaveTextContent(
			'This list still has items, so it was not deleted.'
		);
		const hide = screen.getByRole('button', { name: 'Hide it instead' }).closest('form')!;
		expect(hide).toHaveAttribute('action', '?/setActive');
		expect((hide.querySelector('input[name="active"]') as HTMLInputElement).value).toBe('false');
		expect(deleteCard()).toContainElement(hide);
	});

	it('says a refused list is already hidden instead of offering to hide it', () => {
		renderTab(false, { deleteListRefused: true } as ActionData);
		expect(screen.getByRole('alert')).toHaveTextContent('It is already hidden from givers.');
		expect(screen.queryByRole('button', { name: 'Hide it instead' })).toBeNull();
	});

	it('reports a failed delete without offering to hide', () => {
		renderTab(true, { deleteListError: 'Could not delete the list.' } as ActionData);
		expect(screen.getByRole('alert')).toHaveTextContent('Could not delete the list.');
		expect(screen.queryByRole('button', { name: 'Hide it instead' })).toBeNull();
	});

	it('shows no refusal or failure on a plain render', () => {
		renderTab(true);
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.queryByRole('button', { name: 'Hide it instead' })).toBeNull();
	});
});
