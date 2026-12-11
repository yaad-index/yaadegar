import { describe, it, expect } from 'vitest';
import '@testing-library/jest-dom/vitest';
import { render, screen } from '@testing-library/svelte';
import Page from './+page.svelte';
import type { PageData } from './$types';

// #510: a hidden list is marked on the owner's list of lists, so the owner can see
// which lists givers can no longer reach without opening each one.

const data = (): PageData =>
	({
		lists: [
			{ id: 'l1', title: 'Shown list', item_count: 2, item_previews: [], active: true },
			{ id: 'l2', title: 'Hidden list', item_count: 3, item_previews: [], active: false }
		],
		form: { id: 'create', valid: true, posted: false, errors: {}, data: { title: '' } }
		// eslint-disable-next-line @typescript-eslint/no-explicit-any
	}) as any;

describe('hidden lists on the owner dashboard (#510)', () => {
	it('marks only the hidden list', () => {
		render(Page, { props: { data: data() } });
		const card = (title: string) => screen.getByText(title).closest('li') as HTMLElement;
		expect(card('Hidden list')).toHaveTextContent('Hidden');
		expect(card('Shown list')).not.toHaveTextContent('Hidden');
	});
});
