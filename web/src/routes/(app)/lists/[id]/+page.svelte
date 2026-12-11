<script lang="ts">
	import { tick } from 'svelte';
	import { superForm } from 'sveltekit-superforms';
	import type { SubmitFunction } from '@sveltejs/kit';
	import { enhance as formEnhance } from '$app/forms';
	import { resolve } from '$app/paths';
	import { replaceState } from '$app/navigation';
	import { page } from '$app/state';
	import Tabs from '$lib/components/Tabs.svelte';
	import Button from '$lib/components/Button.svelte';
	import Field from '$lib/components/Field.svelte';
	import { neighbourIds, restoreRowFocus } from '$lib/row-focus';
	import type { PageData, ActionData } from './$types';

	let { data, form: actionForm }: { data: PageData; form: ActionData } = $props();
	// #337: a success banner outlives the state it describes. SvelteKit keeps the
	// `form` prop until the next action result or a navigation, so "Settings saved."
	// stays on screen while the user edits a control afterwards — and the page then
	// renders a saved state and an unsaved one identically, which is the same harm as
	// giving no feedback at all.
	//
	// Held by identity rather than as a boolean flag: an action result is a fresh
	// object, so `actionForm !== <what was edited past>` is false again the moment the
	// next result arrives. Nothing has to remember to reset it, and no effect has to
	// watch the prop — the two cases that a flag gets wrong are a second save in a row
	// (same value, new object) and a result that arrives while an edit is in flight.
	//
	// Success only, deliberately not the errors. The two directions are not
	// symmetrical: a stale success understates a problem and removes the reason to
	// look any further, while a stale error overstates one and is the very thing the
	// user is editing in response to — dropping it on the first keystroke would delete
	// the instruction while it is being followed. A new result replaces it either way.
	//
	// $state.raw, not $state: plain $state deep-proxies an object, so storing the
	// result would store a PROXY of it, and `actionForm !== settingsEditedSince` would
	// then be true forever — the banner would never clear, which is the bug this is
	// fixing. Nothing here reads into the result; it is held only to be compared by
	// reference, which is exactly what raw state is for. Reassignment still triggers.
	let settingsEditedSince = $state.raw<ActionData | undefined>(undefined);
	let importEditedSince = $state.raw<ActionData | undefined>(undefined);
	// Import result surfaced from the ?/import action (aliased so it doesn't collide
	// with the superForm `form` store below).
	const imported = $derived(
		actionForm && actionForm !== importEditedSince && 'imported' in actionForm
			? actionForm.imported
			: undefined
	);
	const importError = $derived(
		actionForm && 'importError' in actionForm ? actionForm.importError : undefined
	);
	const importRowErrors = $derived<{ row: number; message: string }[]>(
		actionForm && 'importRowErrors' in actionForm
			? ((actionForm.importRowErrors as { row: number; message: string }[]) ?? [])
			: []
	);
	// Settings result (#313). The ?/settings action has always returned both of these
	// and nothing read either, so the form gave no feedback in either direction: a
	// rejected save left the refused value sitting in the control with nothing on the
	// page to say it had not taken. Read the same way as the import result above, and
	// rendered with the same treatment, so the two forms on this tab behave alike.
	const settingsError = $derived(
		actionForm && 'settingsError' in actionForm ? actionForm.settingsError : undefined
	);
	const settingsSaved = $derived(
		actionForm && actionForm !== settingsEditedSince && 'settingsSaved' in actionForm
			? actionForm.settingsSaved
			: undefined
	);
	// Hide / show and delete (#510). `active: false` is the list-level hide: givers who
	// open the share link are told the list is no longer active, and the owner keeps
	// everything. It is also what a refused delete points at, since the backend will
	// not delete a list that still has items (#487).
	const hidden = $derived(data.list.active === false);
	const activeSaved = $derived(
		actionForm && 'activeSaved' in actionForm ? actionForm.activeSaved : undefined
	);
	const deleteListRefused = $derived(
		actionForm && 'deleteListRefused' in actionForm ? actionForm.deleteListRefused : false
	);
	const deleteListError = $derived(
		actionForm && 'deleteListError' in actionForm ? actionForm.deleteListError : undefined
	);
	// Deleting cannot be undone, so it asks first. The answer goes to enhance's
	// cancel(): enhance submits from its own submit listener and does not look at
	// defaultPrevented, so preventing the event alone would not stop the request.
	const confirmDeleteList: SubmitFunction = ({ cancel }) => {
		if (!confirm(`Delete “${data.list.title}”? This can't be undone.`)) cancel();
	};
	const activeError = $derived(
		actionForm && 'activeError' in actionForm ? actionForm.activeError : undefined
	);
	// superForm captures the initial form once and owns its reactivity thereafter.
	// resetForm:false is load-bearing: the ?/preview action returns the scraped draft
	// (name/url/image/price) as a success result, and the library default (resetForm:
	// true) would wipe $form back to empty on every success — discarding the prefill
	// and the pasted URL. With it off, a preview keeps the fetched values; a real add
	// clears the form because the ?/add success returns a fresh empty form (server).
	// The add form's price is entered in major units and drives the hidden price_minor
	// the ?/add action reads (see the 100-subunit note on the server). null = no price.
	let priceAmount = $state<number | null>(null);
	// The selected reserver tier, bound so the registered-tier warning reacts live to
	// the choice (ADR-0012 Decision 5). Initialized from the list's current override.
	// svelte-ignore state_referenced_locally
	let reserverTier = $state(data.list.reserver_tier ?? '');
	// svelte-ignore state_referenced_locally
	const { form, errors, message, enhance, submitting } = superForm(data.addForm, {
		resetForm: false,
		// After any successful update, reflect the (possibly scraped or cleared) price
		// into the amount input: a ?/preview brings a scraped price; a successful ?/add
		// returns a fresh empty form.
		onUpdated({ form }) {
			priceAmount = form.data.price_minor != null ? form.data.price_minor / 100 : null;
		}
	});

	// Which tab is active. Local reactive state, bound into <Tabs>, so a click
	// switches the panel immediately — the visible panel keys off this state and does
	// NOT depend on the URL re-deriving (the earlier version relied on a shallow-routing
	// URL update to re-fire a derived value, which it does not, so clicks were inert).
	// Initialized from the URL (?tab=settings) so a reload or a shared link lands on
	// the same tab; default is the List (items) view (#128).
	let activeTab = $state(page.url.searchParams.get('tab') === 'settings' ? 'settings' : 'list');
	// Mirror the active tab into the URL for deep-link / reload persistence, without a
	// navigation (so in-progress form state survives a tab switch). <Tabs> owns the
	// immediate visual switch; this only keeps the URL in step.
	function mirrorTabToUrl(tab: string) {
		const url = new URL(page.url);
		if (tab === 'settings') url.searchParams.set('tab', 'settings');
		else url.searchParams.delete('tab');
		// resolve() can't see through the runtime query, and this never leaves the route.
		// eslint-disable-next-line svelte/no-navigation-without-resolve
		replaceState(url, {});
	}
	// Each tab carries a real href so a no-JS click is a normal navigation that still
	// lands on the right tab (the panel is chosen from the URL on load).
	function tabHref(tab: 'list' | 'settings') {
		const base = resolve('/(app)/lists/[id]', { id: data.list.id ?? '' });
		return tab === 'settings' ? `${base}?tab=settings` : base;
	}
	const listTabs = $derived([
		{ id: 'list', label: 'List', href: tabHref('list') },
		{ id: 'settings', label: 'Settings', href: tabHref('settings') }
	]);

	// The public giver link is this list's share slug on the current (tenant) origin.
	const shareUrl = $derived(`${page.url.origin}/l/${data.list.share_slug ?? ''}`);
	let copied = $state<'idle' | 'ok' | 'fail'>('idle');
	let resetTimer: ReturnType<typeof setTimeout> | undefined;
	async function copyShare() {
		clearTimeout(resetTimer);
		try {
			await navigator.clipboard.writeText(shareUrl);
			copied = 'ok';
		} catch {
			copied = 'fail';
		}
		resetTimer = setTimeout(() => (copied = 'idle'), 2500);
	}

	// Availability is derived by the backend; it never carries reserver identity
	// (ADR-0002 §5). We show only the state and the reserved count.
	const availabilityLabel: Record<string, string> = {
		available: 'Available',
		reserved: 'Reserved',
		co_buying: 'Co-buying',
		purchased: 'Purchased'
	};
	// Status-chip tints. The design specifies two states — Available (green) and
	// Reserved (amber) — so those follow the export; amber is not in the token set
	// yet (flagged). co_buying/purchased are not in the design; they get restrained
	// stand-ins (gold accent / neutral) pending the designer.
	const availabilityChip: Record<string, string> = {
		available: 'bg-green-tint text-green',
		reserved: 'bg-amber-50 text-amber-700',
		co_buying: 'bg-gold-tint text-gold',
		purchased: 'bg-surface-alt text-ink-muted'
	};

	// Archive (#419). Live and archived items arrive in one list — the owner view is
	// the only read that includes archived ones, because archiving is reversible and
	// an owner who cannot see an archived item cannot put it back. They are split
	// here rather than on the server so a single fetch serves both groups.
	const liveItems = $derived(data.items.filter((i) => !i.archived_at));
	const archivedItems = $derived(data.items.filter((i) => i.archived_at));

	// The archive result. It names the item because by the time it renders, that
	// item's row has moved to the other group — a message that cannot say WHICH
	// item was archived is one the owner has to go and verify.
	//
	// ⚠️ Deliberately NOT held by identity the way the settings and import results
	// above are (#337), and the difference is in what the message claims rather
	// than in how it is read. "Settings saved." describes a state the next
	// keystroke falsifies, so it has to be invalidated when the user starts
	// editing again. "Archived “X”." describes a completed act, and no later
	// editing makes it untrue — there is no continuous-input state here to go
	// stale against. A guard copied across for symmetry would guard nothing while
	// implying it guarded something (caught in review on #427).
	const archiveResult = $derived(
		actionForm && 'archivedName' in actionForm ? actionForm : undefined
	);
	const archiveError = $derived(
		actionForm && 'archiveError' in actionForm ? actionForm.archiveError : undefined
	);
	// Delete reports through the same two regions as archive (#461): it is the other
	// way to take an item off the list, and the owner reads both results in one place.
	const deleteResult = $derived(actionForm && 'deletedName' in actionForm ? actionForm : undefined);
	const deleteError = $derived(
		actionForm && 'deleteError' in actionForm ? actionForm.deleteError : undefined
	);
	// Copy for each warning code. The backend sends a code, never a sentence, so the
	// wording lives here and can be reworded without a contract change (#419 Q2).
	const archiveWarningCopy: Record<string, string> = {
		cobuy_match_pending:
			'Two givers were part-way through arranging a co-buy for it. Their pledges are untouched, but they can no longer finish here.'
	};

	// Delete, Archive and Put back remove the row whose button started them, so
	// after the reload focus is put on the neighbouring row of the same group, or on
	// a heading once that group is empty (#428). The neighbours are read at submit,
	// before the reload changes the groups.
	let itemsHeading = $state<HTMLElement>();
	let archivedHeading = $state<HTMLElement>();
	function rowAction(id: string, group: 'live' | 'archived'): SubmitFunction {
		return ({ submitter }) => {
			const rows = group === 'live' ? liveItems : archivedItems;
			const candidates = neighbourIds(
				rows.map((i) => i.id ?? ''),
				id
			);
			return async ({ update }) => {
				await update();
				await tick();
				restoreRowFocus(
					document,
					submitter,
					candidates,
					group === 'live' ? [itemsHeading] : [archivedHeading, itemsHeading]
				);
			};
		};
	}

	// Which item's editor is open (only one at a time).
	let editingId = $state<string | null>(null);

	// Close the editor once its save succeeds; otherwise keep it open with the error.
	const onEditSubmit = () => {
		return async ({
			result,
			update
		}: {
			result: { type: string };
			update: () => Promise<void>;
		}) => {
			await update();
			if (result.type === 'success') editingId = null;
		};
	};
</script>

<svelte:head><title>{data.list.title} · Yaadegar</title></svelte:head>

<a
	href={resolve('/(app)/lists')}
	class="font-ui text-ui text-ink-muted transition-colors hover:text-ink">← Your lists</a
>
<h1 class="display-list-title mt-1 font-display text-ink-heading">{data.list.title}</h1>
{#if hidden}
	<span
		class="mt-2 inline-block rounded-card bg-surface-alt px-2 py-0.5 font-ui text-chip text-ink-muted"
		>Hidden from givers</span
	>
{/if}
{#if data.descriptionHtml}
	<!-- data.descriptionHtml is sanitized server-side (renderNote: marked → sanitize-html
	     tight allowlist); {@html} only ever touches this pre-sanitized field (#143, ADR-0006). -->
	<!-- eslint-disable svelte/no-at-html-tags -->
	<div class="prose prose-sm mt-2 max-w-none text-ink">{@html data.descriptionHtml}</div>
	<!-- eslint-enable svelte/no-at-html-tags -->
{/if}

<!-- Tabs: List (items — the primary view) and Settings (list-level config +
     import/export). The visible panel keys off `activeTab` (bound into <Tabs>), so a
     click switches immediately; the choice is mirrored to ?tab=settings for a
     deep-linkable / reload-stable URL (#128). -->
<Tabs tabs={listTabs} bind:active={activeTab} onselect={mirrorTabToUrl} label="List sections" />

{#if activeTab === 'settings'}
	<!-- List settings: reserver tier (#126) + co-buy default (#100) + thank-you note
	     default (#22). allow_cobuy and thank_you are overridable per item; the
	     reserver tier is a list-level setting only. Migrated to the design system
	     (#222): matches the sibling List tab's card / label / input / Button
	     treatment so the two tabs of this page do not diverge. -->
	<section class="mt-6 rounded-card border border-line bg-surface p-4">
		<p class="font-display text-title text-ink-heading">List settings</p>
		<!-- reset:false (#305). enhance resets the <form> on a successful submit, which
		     is right for a form that creates something and wrong for one that edits
		     what already exists: the reset drops every control back to its markup
		     default. "Who can reserve" is the field that shows it, because it is the
		     only one here driven by bind:value rather than a data-derived selected
		     attribute — after the reset the element sits on its first option,
		     "Inherit default", while the chosen tier is already saved and the bound
		     state still holds it. Nothing re-asserts the value, so the display
		     contradicts the stored setting until a reload. -->
		<!-- Both events, on the form rather than per control (#337): the handler has to
		     fire for every kind of input this form holds, and which of the two a control
		     emits varies — textareas emit input, a select or a checkbox emits both. One
		     listener on the container catches them all as they bubble, and stays correct
		     when a control is added later; assignment is idempotent, so a control that
		     emits both costs nothing. -->
		<form
			method="post"
			action="?/settings"
			use:formEnhance={() =>
				({ update }) =>
					update({ reset: false })}
			oninput={() => (settingsEditedSince = actionForm)}
			onchange={() => (settingsEditedSince = actionForm)}
			class="mt-4 space-y-4"
		>
			<!-- Title (#404). First field on the tab: it is the list's name, and it is what
			     an owner comes to this form to change. `required` blocks the obvious blank
			     submit in the browser; the server refuses it regardless, since a title has
			     no valid empty state. No maxlength — neither list creation nor the backend
			     caps a title, and a cap invented only here would make a title that is fine
			     to create impossible to re-save. -->
			<label class="block">
				<span class="mb-1 block font-ui text-ui font-medium text-ink">Title</span>
				<input
					id="list-title"
					name="title"
					type="text"
					required
					value={data.list.title ?? ''}
					class="h-12 w-full rounded-card border border-line bg-surface px-3 font-ui text-body text-ink placeholder:text-ink-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
				/>
				<p class="mt-1 font-ui text-ui text-ink-muted">
					Shown on your list, on its share link and on your shared page.
				</p>
			</label>
			<label class="block">
				<span class="mb-1 block font-ui text-ui font-medium text-ink">Description</span>
				<textarea
					id="list-description"
					name="description"
					rows="3"
					maxlength="2000"
					class="w-full rounded-card border border-line bg-surface p-3 font-ui text-body text-ink placeholder:text-ink-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
					placeholder="Shown to givers at the top of your list. Light markdown (bold, italic, links, lists). Leave blank for none."
					>{data.list.description ?? ''}</textarea
				>
				<p class="mt-1 font-ui text-ui text-ink-muted">
					Supports light markdown; links open in a new tab. Max 2000 characters.
				</p>
			</label>
			<!-- Owner-page inclusion (#308). This governs listing ONLY — the list's own
			     share link works exactly the same either way, which is the point of the
			     flag and the thing most likely to be misread, so the copy says it rather
			     than leaving it to be inferred. current_visibility rides along so that
			     unchecking a list that was `unlisted` does not rewrite it to `private`. -->
			<div class="rounded-card bg-surface-alt p-3">
				<label class="flex items-start gap-3">
					<input
						type="checkbox"
						name="listed"
						checked={data.list.visibility === 'public'}
						class="mt-1 h-4 w-4 shrink-0 rounded border-line text-primary focus-visible:ring-2 focus-visible:ring-primary"
					/>
					<span class="min-w-0">
						<span class="block font-ui text-ui font-medium text-ink">Show on my shared page</span>
						<span class="mt-0.5 block font-ui text-ui text-ink-muted">
							Adds this list to the one link that shows all your shared lists. Its own share link
							keeps working either way — turning this off only takes it off that page.
						</span>
					</span>
				</label>
				<input type="hidden" name="current_visibility" value={data.list.visibility ?? 'private'} />
			</div>
			<div class="flex flex-col gap-4 sm:flex-row">
				<label class="block sm:flex-1">
					<span class="mb-1 block font-ui text-ui font-medium text-ink">Group-buying default</span>
					<select
						id="list-allow-cobuy"
						name="allow_cobuy"
						class="h-12 w-full rounded-card border border-line bg-surface px-3 font-ui text-body text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
					>
						<option value="true" selected={data.list.allow_cobuy !== false}>Allowed</option>
						<option value="false" selected={data.list.allow_cobuy === false}>Not allowed</option>
					</select>
				</label>
				<label class="block sm:flex-1">
					<span class="mb-1 block font-ui text-ui font-medium text-ink">Who can reserve</span>
					<!-- bind:value drives the live warning below; the value still posts as
					     reserver_tier. Empty = inherit the instance default (null, three-state). -->
					<select
						id="list-reserver-tier"
						name="reserver_tier"
						bind:value={reserverTier}
						class="h-12 w-full rounded-card border border-line bg-surface px-3 font-ui text-body text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
					>
						<option value="">Inherit default</option>
						<option value="full_guest">Anyone</option>
						<option value="email_confirmed">Require email confirmation</option>
						<option value="registered">Require an account</option>
					</select>
				</label>
			</div>
			<div role="status">
				{#if reserverTier === 'registered' && !data.registrationEnabled}
					<!-- Amber is not in the design token set yet (flagged separately); kept as a
					     semantic warning, aligned to the card / font-ui rhythm. -->
					<p class="rounded-card bg-amber-50 p-3 font-ui text-ui text-amber-800">
						Self-registration is disabled on this instance, so only operator-created accounts can
						reserve on this list.
					</p>
				{/if}
			</div>
			<label class="block">
				<span class="mb-1 block font-ui text-ui font-medium text-ink">Thank-you note (default)</span
				>
				<textarea
					id="list-thank-you"
					name="thank_you_template"
					rows="2"
					class="w-full rounded-card border border-line bg-surface p-3 font-ui text-body text-ink placeholder:text-ink-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
					placeholder="Emailed to a giver after they reserve. Use {'{item}'} for the item name. Leave blank for no note."
					>{data.list.thank_you_template ?? ''}</textarea
				>
				<p class="mt-1 font-ui text-ui text-ink-muted">
					One-way: the giver never sees your list, and you never learn who reserved.
				</p>
			</label>
			<Button type="submit">Save settings</Button>
		</form>
		<!-- Directly below the Save button, matching the import block's placement and
		     roles: the outcome has to be visible where the action was taken, because
		     the control keeps showing the value the server just refused.
		     Each role="status" region on this page is always rendered and only its
		     content is conditional: assistive technology announces a change to a
		     region it already knows about, and one inserted with its text already in
		     it is announced unreliably or not at all (#428). -->
		{#if settingsError}
			<p class="mt-2 font-ui text-ui text-red-600" role="alert">{settingsError}</p>
		{/if}
		<div role="status">
			{#if settingsSaved && !settingsError}
				<p class="mt-2 font-ui text-ui text-green">Settings saved.</p>
			{/if}
		</div>
	</section>

	<!-- Hide / show (#510): the list-level `active` flag, which until now only the API
	     could set. Its own form rather than a field of the settings form, because it
	     changes what givers can reach right away and a save button that also commits
	     it alongside a title edit would hide that. The button says which state it
	     sets, so a resubmit from a stale page repeats the request rather than undoing
	     it. -->
	<section class="mt-4 rounded-card border border-line bg-surface p-4">
		<p class="font-display text-title text-ink-heading">Hide from givers</p>
		{#if hidden}
			<p class="mt-1 font-ui text-ui text-ink-muted">
				This list is hidden. Givers who open its share link are told it is no longer active. You
				keep the list, its items and its reservations.
			</p>
		{:else}
			<p class="mt-1 font-ui text-ui text-ink-muted">
				Hiding closes the share link: givers who open it are told the list is no longer active. You
				keep the list, its items and its reservations, and can show it again at any time.
			</p>
		{/if}
		<form method="post" action="?/setActive" use:formEnhance class="mt-4">
			<input type="hidden" name="active" value={hidden ? 'true' : 'false'} />
			<Button type="submit" variant="secondary">{hidden ? 'Show list again' : 'Hide list'}</Button>
		</form>
		{#if activeError}
			<p class="mt-2 font-ui text-ui text-red-600" role="alert">{activeError}</p>
		{/if}
		<div role="status">
			{#if activeSaved !== undefined && !activeError}
				<p class="mt-2 font-ui text-ui text-green">
					{activeSaved ? 'The list is visible to givers again.' : 'The list is hidden from givers.'}
				</p>
			{/if}
		</div>
	</section>

	<!-- Import / export: back up or move the item catalog (#26). It never includes
	     who reserved — items only. -->
	<section class="mt-4 rounded-card border border-line bg-surface p-4">
		<p class="font-display text-title text-ink-heading">Import / export</p>
		<p class="mt-1 font-ui text-ui text-ink-muted">
			Back up your items or move them elsewhere. Never includes who reserved.
		</p>
		<!-- Disclosed rather than silent (#419): an export that quietly drops rows is a
		     bad surprise even when the omission is correct. The file has no field that
		     marks an item finished, so an archived item carried into a backup would come
		     back from a re-import live and reservable. -->
		<p class="mt-1 font-ui text-ui text-ink-muted">
			Archived items are not included — an export is a snapshot of the list as it stands.
		</p>

		<!-- Same treatment as the settings form above (#337). Both blocks sit on this tab
		     and behaved identically before, so fixing one alone would leave two adjacent
		     forms differing for no reason a reader could infer. Here the only control is
		     the file input, so "editing" is choosing a different file — which is exactly
		     the moment "Imported 12 item(s)." stops describing what the form is about to
		     do. A file input emits change; the input event is listened for alongside it
		     for the same reason as above, rather than relying on which one fires. -->
		<form
			method="post"
			action="?/import"
			enctype="multipart/form-data"
			use:formEnhance
			oninput={() => (importEditedSince = actionForm)}
			onchange={() => (importEditedSince = actionForm)}
			class="mt-4 flex flex-wrap items-center gap-2"
		>
			<input
				type="file"
				name="file"
				accept=".json,.csv,application/json,text/csv"
				class="font-ui text-ui text-ink"
			/>
			<Button type="submit">Import</Button>
		</form>
		<div role="status">
			{#if imported !== undefined}
				<p class="mt-2 font-ui text-ui text-green">Imported {imported} item(s).</p>
			{/if}
		</div>
		{#if importError}
			<p class="mt-2 font-ui text-ui text-red-600" role="alert">{importError}</p>
			{#if importRowErrors.length > 0}
				<ul class="mt-1 list-inside list-disc font-ui text-ui text-red-600">
					{#each importRowErrors as e (e.row)}
						<li>Row {e.row}: {e.message}</li>
					{/each}
				</ul>
			{/if}
		{/if}

		<div class="mt-4 flex flex-col gap-2 sm:flex-row">
			<!-- eslint-disable svelte/no-navigation-without-resolve -- resolved path + a
			     ?format query the rule can't see through; both are internal download routes. -->
			<a
				class="inline-flex h-12 flex-1 items-center justify-center rounded-card border border-line bg-surface px-6 font-ui text-ui font-medium text-ink transition-colors hover:bg-surface-alt focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
				href={`${resolve('/(app)/lists/[id]/export', { id: data.list.id ?? '' })}?format=json`}
				download>Export JSON</a
			>
			<a
				class="inline-flex h-12 flex-1 items-center justify-center rounded-card border border-line bg-surface px-6 font-ui text-ui font-medium text-ink transition-colors hover:bg-surface-alt focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
				href={`${resolve('/(app)/lists/[id]/export', { id: data.list.id ?? '' })}?format=csv`}
				download>Export CSV</a
			>
			<!-- eslint-enable svelte/no-navigation-without-resolve -->
		</div>
	</section>

	<!-- Delete (#510). Last on the tab, as the one step that cannot be undone. The
	     backend refuses a list that still has items, and a list with items is the case
	     hiding exists for, so a refusal offers that right where it lands. -->
	<section class="mt-4 rounded-card border border-line bg-surface p-4">
		<p class="font-display text-title text-ink-heading">Delete list</p>
		<p class="mt-1 font-ui text-ui text-ink-muted">
			A list can be deleted only when it has no items, archived ones included. To stop givers
			reaching a list you want to keep, hide it instead.
		</p>
		<form method="post" action="?/deleteList" use:formEnhance={confirmDeleteList} class="mt-4">
			<Button type="submit" variant="secondary">Delete list</Button>
		</form>
		{#if deleteListRefused}
			<div class="mt-2" role="alert">
				<p class="font-ui text-ui text-red-600">
					This list still has items, so it was not deleted.{hidden
						? ' It is already hidden from givers.'
						: ''}
				</p>
			</div>
			{#if !hidden}
				<form method="post" action="?/setActive" use:formEnhance class="mt-2">
					<input type="hidden" name="active" value="false" />
					<Button type="submit" variant="secondary">Hide it instead</Button>
				</form>
			{/if}
		{/if}
		{#if deleteListError}
			<p class="mt-2 font-ui text-ui text-red-600" role="alert">{deleteListError}</p>
		{/if}
	</section>
{:else}
	<!-- Share panel on a rose tint. The selectable input is always the fallback (works with
	     no JS and in non-secure contexts); the Copy button is a progressive enhancement.
	     shareUrl derives from the request origin + the /l/<slug> route — NOT a hardcoded
	     domain (the export's yaadegar.app/list/… is a mock; #209 gotcha 2). -->
	<section class="mt-4 rounded-card bg-primary-tint p-4">
		<p class="font-ui text-ui font-medium text-ink">Share this list</p>
		<p class="mt-1 font-ui text-ui text-ink-muted">
			Send this link to givers — they can reserve without an account, and you never see who reserved
			what.
		</p>
		<div class="mt-3 flex gap-2">
			<!-- min-w-0 is load-bearing, same mechanism as the edit-item row below: a
			     flex child defaults to min-width:auto, and for a bare <input> that
			     floors at the intrinsic width of its `size` (20 characters). Here that
			     is 244px — smaller than the edit row's 274px because this input is
			     text-ui (14px) rather than text-body (16px), so the number is a
			     property of the type scale and not a constant to copy between rows.
			     Without it the input refuses to shrink and pushes Copy off the page
			     below 367px wide (#393). -->
			<input
				class="h-12 min-w-0 flex-1 rounded-card border border-line bg-surface px-3 font-ui text-ui text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
				readonly
				value={shareUrl}
				aria-label="Public share link"
				onclick={(e) => e.currentTarget.select()}
			/>
			<Button type="button" onclick={copyShare}>Copy</Button>
		</div>
		<div role="status">
			{#if copied === 'ok'}
				<p class="mt-1 font-ui text-ui text-green">Link copied.</p>
			{:else if copied === 'fail'}
				<p class="mt-1 font-ui text-ui text-ink-muted">
					Couldn't copy automatically — select the link above and copy it.
				</p>
			{/if}
		</div>
	</section>

	<!-- Add an item. Every field carries a visible label (the design puts one above
	     each; #210 review): name and url use the Field foundation (label + announced
	     error), which is the pattern #202 established; the number/textarea fields use
	     the wrapping-<label> pattern because Field is a single-string-input component
	     and extending it for numbers/textarea is a foundation change out of scope for a
	     screen PR. Currency stays free-text (a select would narrow accepted values — a
	     behaviour change), flagged for the designer. Field names/actions/bindings
	     unchanged. Shared label styling below matches Field's. -->
	<form
		method="post"
		action="?/add"
		use:enhance
		class="mt-6 space-y-4 rounded-card border border-line bg-surface p-4"
	>
		<p class="font-display text-title text-ink-heading">Add an item</p>
		<div class="flex items-end gap-2">
			<div class="flex-1">
				<Field
					label="Item name"
					name="name"
					placeholder="Item name"
					bind:value={$form.name}
					error={$errors.name?.[0]}
				/>
			</div>
			<label class="block">
				<span class="mb-1 block font-ui text-ui font-medium text-ink">Qty</span>
				<input
					class="h-12 w-20 rounded-card border border-line bg-surface px-3 font-ui text-body text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
					name="quantity_wanted"
					type="number"
					min="1"
					bind:value={$form.quantity_wanted}
				/>
			</label>
		</div>
		<!-- Paste a product link and fetch its details, or fill the fields manually. -->
		<div class="flex items-end gap-2">
			<div class="flex-1">
				<Field
					label="Product link"
					name="url"
					placeholder="Paste a product link (optional)"
					bind:value={$form.url}
					error={$errors.url?.[0]}
				/>
			</div>
			<Button type="submit" formaction="?/preview" variant="secondary" disabled={$submitting}>
				Fetch
			</Button>
		</div>
		<!-- Image link (#414). This was a hidden input the preview alone could fill, which
		     made a failed scrape unrecoverable: no image, and no way to supply one. It is
		     an ordinary field now, prefilled by Fetch when that works and typed by hand
		     when it does not. The thumbnail moved here from the price row so the preview
		     sits with the field it previews rather than beside the currency box. -->
		<!-- Carries what the last scrape put in the image box, so ?/preview can tell a
		     scraped value from a typed one without any client-side bookkeeping. -->
		<input type="hidden" name="image_from_scrape" bind:value={$form.image_from_scrape} />
		<div class="flex items-end gap-2">
			<div class="flex-1">
				<Field
					label="Image link"
					name="image_url"
					placeholder="Image URL (optional)"
					hint="Fetch fills this in when the page has an image. Paste or edit it yourself if not."
					bind:value={$form.image_url}
				/>
			</div>
			{#if $form.image_url}
				<img
					src={$form.image_url}
					alt=""
					class="mb-1 h-12 w-12 rounded-card border border-line object-cover"
				/>
			{/if}
		</div>
		<!-- Editable price (major units) + currency: prefilled from a scrape but editable or
		     clearable. The amount drives the hidden price_minor the ?/add action reads. -->
		<input
			type="hidden"
			name="price_minor"
			value={priceAmount == null ? '' : Math.round(priceAmount * 100)}
		/>
		<div class="flex flex-wrap items-end gap-2">
			<label class="block">
				<span class="mb-1 block font-ui text-ui font-medium text-ink">Price</span>
				<input
					class="h-12 w-28 rounded-card border border-line bg-surface px-3 font-ui text-body text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
					type="number"
					step="0.01"
					min="0"
					inputmode="decimal"
					placeholder="Price"
					bind:value={priceAmount}
				/>
			</label>
			<label class="block">
				<span class="mb-1 block font-ui text-ui font-medium text-ink">Currency</span>
				<input
					class="h-12 w-20 rounded-card border border-line bg-surface px-3 font-ui text-body uppercase text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
					name="price_currency"
					maxlength="3"
					placeholder="USD"
					bind:value={$form.price_currency}
				/>
			</label>
			{#if priceAmount != null && !$form.price_currency}
				<span class="mb-3 font-ui text-ui text-red-600">Add a 3-letter currency for the price.</span
				>
			{/if}
		</div>
		<label class="block">
			<span class="mb-1 block font-ui text-ui font-medium text-ink">Note</span>
			<textarea
				class="w-full rounded-card border border-line bg-surface p-3 font-ui text-body text-ink placeholder:text-ink-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
				name="note"
				rows="2"
				placeholder="Optional — supports light markdown"
				bind:value={$form.note}></textarea>
		</label>
		<div class="flex items-center gap-3">
			<Button type="submit" disabled={$submitting}>Add item</Button>
			{#if $message}<span class="font-ui text-ui text-ink-muted">{$message}</span>{/if}
		</div>
	</form>

	<!-- Your items -->
	<h2 bind:this={itemsHeading} tabindex="-1" class="mt-8 font-display text-title text-ink-heading">
		Your items
	</h2>

	<!-- Archive feedback (#419). The archive succeeds even when it warns, so the
	     warning renders under a success line rather than in place of one — the owner
	     needs to know it happened AND what it affected, and showing only the warning
	     would read as a refusal. -->
	{#if archiveError}
		<p class="mt-2 font-ui text-ui text-red-600" role="alert">{archiveError}</p>
	{/if}
	{#if deleteError}
		<p class="mt-2 font-ui text-ui text-red-600" role="alert">{deleteError}</p>
	{/if}
	<div role="status">
		{#if archiveResult && 'archived' in archiveResult}
			<div class="mt-2">
				<p class="font-ui text-ui text-green">
					Archived{archiveResult.archivedName ? ` “${archiveResult.archivedName}”` : ''}. It is off
					your public list and nobody can reserve it.
				</p>
				{#each archiveResult.archiveWarnings ?? [] as code (code)}
					{#if archiveWarningCopy[code]}
						<p class="mt-1 font-ui text-ui text-amber-700">{archiveWarningCopy[code]}</p>
					{/if}
				{/each}
			</div>
		{:else if archiveResult && 'unarchived' in archiveResult}
			<p class="mt-2 font-ui text-ui text-green">
				{archiveResult.archivedName ? `“${archiveResult.archivedName}” is` : 'It is'} back on your list.
			</p>
		{:else if deleteResult}
			<p class="mt-2 font-ui text-ui text-green">
				Deleted{deleteResult.deletedName ? ` “${deleteResult.deletedName}”` : ''}.
			</p>
		{/if}
	</div>
	<ul class="mt-3 space-y-3">
		{#each liveItems as item (item.id)}
			{@const id = item.id ?? ''}
			{@const availability = item.availability ?? 'available'}
			<li data-row-id={id} class="rounded-card border border-line bg-surface p-4">
				<div class="flex items-start justify-between gap-3">
					<div class="flex min-w-0 gap-3">
						<!-- Every row carries a thumbnail; an item with no image gets a
						     placeholder glyph rather than nothing (#210 review). -->
						{#if item.image_url}
							<img
								src={item.image_url}
								alt={item.name}
								class="h-14 w-14 shrink-0 rounded-card border border-line object-cover"
							/>
						{:else}
							<div
								class="flex h-14 w-14 shrink-0 items-center justify-center rounded-card border border-line bg-surface-alt text-ink-muted"
								aria-hidden="true"
							>
								<svg
									width="24"
									height="24"
									viewBox="0 0 24 24"
									fill="none"
									stroke="currentColor"
									stroke-width="2"
									stroke-linecap="round"
									stroke-linejoin="round"
								>
									<rect x="3" y="8" width="18" height="4" rx="1" />
									<path d="M12 8v13M5 12v7a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2v-7" />
									<path d="M12 8S9.5 3.5 7.5 4.5 7 8 12 8Zm0 0s2.5-4.5 4.5-3.5S17 8 12 8Z" />
								</svg>
							</div>
						{/if}
						<div class="min-w-0">
							<div class="flex flex-wrap items-center gap-2">
								{#if item.url}
									<!-- eslint-disable svelte/no-navigation-without-resolve -- external, user-provided product URL -->
									<a
										href={item.url}
										class="font-ui text-body font-medium text-ink-heading hover:underline"
										rel="noreferrer"
										target="_blank">{item.name}</a
									>
									<!-- eslint-enable svelte/no-navigation-without-resolve -->
								{:else}
									<span class="font-ui text-body font-medium text-ink-heading">{item.name}</span>
								{/if}
								<!-- The owner sees THAT an item is reserved, never who (ADR-0002 §5) —
								     reserved-state, not reserver-identity (#209 gotcha 3). -->
								<span
									class={`rounded-card px-2 py-0.5 font-ui text-chip ${availabilityChip[availability]}`}
								>
									{availabilityLabel[availability]}
								</span>
							</div>
							<div class="mt-1 font-ui text-ui text-ink-muted">
								Wants {item.quantity_wanted ?? 1}{#if (item.reserved_quantity ?? 0) > 0}
									· {item.reserved_quantity}
									reserved{/if}
							</div>
							{#if data.noteHtml[id]}
								<!-- data.noteHtml is sanitized server-side (marked → sanitize-html tight
								     allowlist); {@html} only ever touches this pre-sanitized field. -->
								<!-- eslint-disable svelte/no-at-html-tags -->
								<div class="prose prose-sm mt-1 max-w-none text-ink">
									{@html data.noteHtml[id]}
								</div>
								<!-- eslint-enable svelte/no-at-html-tags -->
							{/if}
						</div>
					</div>
					<div class="flex shrink-0 gap-3 font-ui text-ui">
						<button
							type="button"
							class="text-ink-muted transition-colors hover:text-ink"
							onclick={() => (editingId = editingId === id ? null : id)}
						>
							{editingId === id ? 'Close' : 'Edit'}
						</button>
						<!-- Archive sits beside Delete on purpose: they are the two ways to
						     take an item off the list, and putting them together is what makes
						     the difference visible at the moment of choosing. Delete stays
						     destructive-red; archive is ordinary, because it is reversible. -->
						<form method="post" action="?/archive" use:formEnhance={rowAction(id, 'live')}>
							<input type="hidden" name="item_id" value={id} />
							<input type="hidden" name="item_name" value={item.name} />
							<button class="text-ink-muted transition-colors hover:text-ink">Archive</button>
						</form>
						<form method="post" action="?/delete" use:formEnhance={rowAction(id, 'live')}>
							<input type="hidden" name="item_id" value={id} />
							<input type="hidden" name="item_name" value={item.name} />
							<button class="text-red-600 transition-colors hover:text-red-700">Delete</button>
						</form>
					</div>
				</div>

				{#if editingId === id}
					<form
						method="post"
						action="?/edit"
						use:formEnhance={onEditSubmit}
						class="mt-4 space-y-3 rounded-card border border-line bg-surface-alt p-4"
					>
						<p class="font-ui text-chip font-medium uppercase tracking-wide text-ink-muted">
							Editing item
						</p>
						<input type="hidden" name="item_id" value={id} />
						<div class="flex gap-2">
							<!-- min-w-0 is load-bearing, not tidiness. A flex child defaults to
							     min-width:auto, and for a bare <input> that floors at the intrinsic
							     width of its `size` (20 characters by default) — 274px in this
							     typeface, against a 290px row that also has to hold the 80px qty
							     box. Without it the input refuses to shrink and pushes qty off the
							     card (#390). The add-item row above escapes this by putting flex-1
							     on a wrapper <div> instead of on the input itself. -->
							<input
								class="h-12 min-w-0 flex-1 rounded-card border border-line bg-surface px-3 font-ui text-body text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
								name="name"
								aria-label="Item name"
								value={item.name}
							/>
							<input
								class="h-12 w-20 rounded-card border border-line bg-surface px-3 font-ui text-body text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
								name="quantity_wanted"
								type="number"
								min="1"
								aria-label="Quantity"
								value={item.quantity_wanted ?? 1}
							/>
						</div>
						<input
							class="h-12 w-full rounded-card border border-line bg-surface px-3 font-ui text-body text-ink placeholder:text-ink-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
							name="url"
							placeholder="Link (optional)"
							value={item.url ?? ''}
						/>
						<!-- Image link (#414): an item's image was previously settable only by a
						     successful scrape at creation, so a wrong or missing one was permanent.
						     Emptying this box removes the image, which the link field above cannot
						     do — see the note in the ?/edit action for why the two differ. -->
						<input
							class="h-12 w-full rounded-card border border-line bg-surface px-3 font-ui text-body text-ink placeholder:text-ink-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
							name="image_url"
							placeholder="Image link (optional — empty removes it)"
							aria-label="Image link"
							value={item.image_url ?? ''}
						/>
						<!-- Editable price (major units) + currency, prefilled from the item.
						     Set-if-present: ?/edit includes price only when an amount is entered;
						     clearing it back to none isn't supported by the current backend PATCH,
						     the same limitation as the other edit fields. -->
						<div class="flex gap-2">
							<input
								class="h-12 w-28 rounded-card border border-line bg-surface px-3 font-ui text-body text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
								name="price_amount"
								type="number"
								step="0.01"
								min="0"
								inputmode="decimal"
								placeholder="Price"
								aria-label="Price"
								value={item.price?.amount_minor != null ? item.price.amount_minor / 100 : ''}
							/>
							<input
								class="h-12 w-20 rounded-card border border-line bg-surface px-3 font-ui text-body uppercase text-ink focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
								name="price_currency"
								maxlength="3"
								placeholder="USD"
								aria-label="Currency"
								value={item.price?.currency ?? ''}
							/>
						</div>
						<textarea
							class="w-full rounded-card border border-line bg-surface p-3 font-ui text-body text-ink placeholder:text-ink-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
							name="note"
							rows="3"
							placeholder="Note (optional — supports light markdown)">{item.note ?? ''}</textarea
						>
						<label class="block font-ui text-ui text-ink-muted">
							Group-buying
							<!-- Per-item co-buy override (#100). "Use list default" keeps the item
							     inheriting; switching to Allowed/Not allowed sets an explicit override. -->
							<select
								name="allow_cobuy"
								class="mt-1 h-12 w-full rounded-card border border-line bg-surface px-3 font-ui text-body text-ink"
							>
								<option value="" selected={item.allow_cobuy == null}>Use list default</option>
								<option value="true" selected={item.allow_cobuy === true}>Allowed</option>
								<option value="false" selected={item.allow_cobuy === false}>Not allowed</option>
							</select>
						</label>
						<div class="font-ui text-ui text-ink-muted">
							<!-- Per-item thank-you override (#22). Checked = inherit the list default
							     (sends null); unchecked = use the textarea (blank = no note for this item). -->
							<label class="flex items-center gap-2">
								<input
									type="checkbox"
									name="thank_you_inherit"
									checked={item.thank_you_template == null}
								/>
								Use list default thank-you note
							</label>
							<textarea
								name="thank_you_template"
								rows="2"
								class="mt-1 w-full rounded-card border border-line bg-surface p-3 font-ui text-body text-ink placeholder:text-ink-muted focus:outline-none focus-visible:ring-2 focus-visible:ring-primary"
								placeholder="Override the thank-you note for this item ({'{item}'} = item name; blank = no note)"
								>{item.thank_you_template ?? ''}</textarea
							>
						</div>
						<div class="flex gap-2">
							<Button type="submit">Save changes</Button>
							<Button type="button" variant="secondary" onclick={() => (editingId = null)}>
								Cancel
							</Button>
						</div>
					</form>
				{/if}
			</li>
		{:else}
			<li
				class="rounded-card border border-line bg-surface p-6 text-center font-ui text-body text-ink-muted"
			>
				{archivedItems.length > 0
					? 'Everything on this list is archived.'
					: 'No items yet — add one above.'}
			</li>
		{/each}
	</ul>

	<!-- Archived items (#419). A separate group rather than muted rows inline: the
	     working list is what the owner acts on, and finished items mixed into it make
	     that list longer every time something is bought. They stay visible because
	     archiving is reversible and an archive nobody can see is a one-way door. -->
	{#if archivedItems.length > 0}
		<h2
			bind:this={archivedHeading}
			tabindex="-1"
			class="mt-8 font-display text-title text-ink-heading"
		>
			Archived ({archivedItems.length})
		</h2>
		<p class="mt-1 font-ui text-ui text-ink-muted">
			Items you have finished with. They are off your public list, nobody can reserve them, and any
			reservation already on them stops being chased. Put one back at any time.
		</p>
		<ul class="mt-3 space-y-3">
			{#each archivedItems as item (item.id)}
				{@const id = item.id ?? ''}
				<li data-row-id={id} class="rounded-card border border-line bg-surface-alt p-4">
					<div class="flex flex-wrap items-start justify-between gap-3">
						<div class="min-w-0">
							<span class="font-ui text-body font-medium text-ink-heading">{item.name}</span>
							<span
								class="ml-2 rounded-card bg-surface px-2 py-0.5 font-ui text-chip text-ink-muted"
							>
								Archived
							</span>
							{#if (item.reserved_quantity ?? 0) > 0}
								<div class="mt-1 font-ui text-ui text-ink-muted">
									{item.reserved_quantity} reserved — the giver was told it came off the list.
								</div>
							{/if}
						</div>
						<div class="flex shrink-0 gap-3 font-ui text-ui">
							<form method="post" action="?/unarchive" use:formEnhance={rowAction(id, 'archived')}>
								<input type="hidden" name="item_id" value={id} />
								<input type="hidden" name="item_name" value={item.name} />
								<button class="text-ink-muted transition-colors hover:text-ink">Put back</button>
							</form>
							<form method="post" action="?/delete" use:formEnhance={rowAction(id, 'archived')}>
								<input type="hidden" name="item_id" value={id} />
								<input type="hidden" name="item_name" value={item.name} />
								<button class="text-red-600 transition-colors hover:text-red-700">Delete</button>
							</form>
						</div>
					</div>
				</li>
			{/each}
		</ul>
	{/if}
{/if}
