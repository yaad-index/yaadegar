import { describe, it, expect, beforeEach } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen } from '@testing-library/svelte';
import { page } from '$app/state';
import Page from './+page.svelte';
import type { PageData, ActionData } from './$types';

// #510: the list-level `active` flag gets a control. What matters to the owner is
// which state the list is in and which state the button will put it in, so both
// are asserted from what renders, including the hidden input the action reads.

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

const toggleForm = () => document.querySelector('form[action="?/setActive"]') as HTMLFormElement;
const wanted = () => (toggleForm().querySelector('input[name="active"]') as HTMLInputElement).value;

describe('hide / show the list (#510)', () => {
	beforeEach(() => {
		page.url = new URL('http://test.local/lists/l1?tab=settings') as typeof page.url;
	});

	it('offers to hide a visible list, and says what hiding does', () => {
		renderTab(true);
		expect(screen.getByRole('button', { name: 'Hide list' })).toBeInTheDocument();
		expect(wanted()).toBe('false');
		expect(toggleForm().closest('section')).toHaveTextContent('no longer active');
		expect(toggleForm().closest('section')).toHaveTextContent('You keep the list');
		expect(screen.queryByText('Hidden from givers', { selector: 'span' })).toBeNull();
	});

	it('offers to show a hidden list again, and marks it hidden under the title', () => {
		renderTab(false);
		expect(screen.getByRole('button', { name: 'Show list again' })).toBeInTheDocument();
		expect(wanted()).toBe('true');
		expect(toggleForm().closest('section')).toHaveTextContent('This list is hidden.');
		expect(screen.getByText('Hidden from givers', { selector: 'span' })).toBeInTheDocument();
	});

	it('confirms a hide', () => {
		renderTab(false, { activeSaved: false } as ActionData);
		const saved = screen.getAllByRole('status').filter((el) => el.textContent?.trim());
		expect(saved).toHaveLength(1);
		expect(saved[0]).toHaveTextContent('The list is hidden from givers.');
	});

	it('confirms a show', () => {
		renderTab(true, { activeSaved: true } as ActionData);
		const saved = screen.getAllByRole('status').filter((el) => el.textContent?.trim());
		expect(saved).toHaveLength(1);
		expect(saved[0]).toHaveTextContent('The list is visible to givers again.');
	});

	it('reports a failed change and does not confirm it', () => {
		renderTab(true, { activeError: 'Could not hide the list.' } as ActionData);
		expect(screen.getByRole('alert')).toHaveTextContent('Could not hide the list.');
		expect(screen.getAllByRole('status').filter((el) => el.textContent?.trim())).toHaveLength(0);
	});
});
