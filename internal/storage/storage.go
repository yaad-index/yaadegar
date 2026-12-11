package storage

import (
	"context"
	"errors"
	"time"

	"github.com/yaad-index/yaadegar/internal/clock"
)

// Sentinel errors drivers must return so callers can branch without depending on
// a specific database's error types.
var (
	// ErrNotFound is returned when a row does not exist within the caller's
	// tenant scope. Note: a row that exists in another tenant is reported as
	// ErrNotFound, never revealed (ADR-0003 §2).
	ErrNotFound = errors.New("storage: not found")
	// ErrConflict is returned on a uniqueness or state conflict (e.g. a
	// duplicate subdomain, share slug, or custom domain).
	ErrConflict = errors.New("storage: conflict")
	// ErrCapacityExceeded is returned by the capacity-guarded creates when an
	// insert would push a total past its cap — a reservation beyond quantity_wanted
	// or a contribution beyond the item price. The check and insert are atomic.
	ErrCapacityExceeded = errors.New("storage: capacity exceeded")
	// ErrTooManyTokens is returned when creating a personal access token would
	// exceed the account's limit of active tokens (ADR-0016 §6).
	ErrTooManyTokens = errors.New("storage: too many active tokens")
	// ErrCrossTrackConflict is returned by the capacity-guarded creates when the
	// other giving track already holds the item: a reserve on an item with a live
	// co-buy, or a contribution on an item with an active reservation. Reserve and
	// co-buy are mutually exclusive per item (#93); the check runs inside the shared
	// item lock so concurrent attempts can't both start.
	ErrCrossTrackConflict = errors.New("storage: cross-track conflict")
	// ErrInvalidSubdomain is returned by CreateTenant for an empty subdomain. The
	// full format + reserved-name policy is enforced at the provisioning boundary
	// (see internal/tenant); this is the storage floor.
	ErrInvalidSubdomain = errors.New("storage: invalid subdomain")
	// ErrInvalidListTitle is returned by the list writes for a title that is empty
	// or only whitespace (#406). A list's name had been validated nowhere but the
	// web forms, and the two of them disagreed — creation accepted a whitespace-only
	// title that the settings form would then refuse to re-save. This is the storage
	// floor, so the rule holds for every API client rather than for the surfaces that
	// happen to check first.
	ErrInvalidListTitle = errors.New("storage: invalid list title")
	// ErrListNotEmpty is returned by ListRepo.Delete for a list that still has
	// items, archived ones included (#487). The list and everything on it are left
	// as they were.
	ErrListNotEmpty = errors.New("storage: list not empty")
)

// Driver selects a backing database.
type Driver string

const (
	DriverSQLite   Driver = "sqlite"
	DriverPostgres Driver = "postgres"
)

// Config selects and locates the database. It is populated from the app config
// (file < env < flag) and passed to a driver's Open.
type Config struct {
	Driver Driver
	DSN    string
	// Clock stamps every server-set timestamp the store writes. Nil means the
	// wall clock. A test that fakes time passes its fake here too, so a stored
	// timestamp and the faked present come from the same clock (#433).
	Clock clock.Clock
}

// Page is an offset/limit window (ADR-0002 §8). Repositories that return
// collections also return the unpaged total.
type Page struct {
	Limit  int
	Offset int
}

// ArchivedFilter says whether a read includes archived items (#419).
//
// It is a named type rather than a bool because the call sites are what decide
// whether an archived item is visible to a giver, and `true` at a call site says
// nothing about which way it points. The zero value EXCLUDES, deliberately: a
// caller added later that does not think about archiving gets the giver-safe
// reading, and the failure that leaves is an owner who cannot see an item they
// archived — annoying and immediately visible — rather than an archived item
// still sitting on a public list, which is silent and is the bug this exists to
// fix.
type ArchivedFilter int

const (
	// ExcludeArchived omits archived items. The default, and correct for every
	// giver-facing read.
	ExcludeArchived ArchivedFilter = iota
	// IncludeArchived returns archived items alongside live ones. Owner-facing
	// reads use it, because archiving is reversible and an owner who cannot see
	// an archived item cannot un-archive it.
	IncludeArchived
)

// Store is the top-level persistence handle. Tenant resolution and migrations
// live here; **all domain data access is reached only through ForTenant**, so no
// query can be issued without a tenant scope (ADR-0003 §2). CreateTenant and the
// TenantBy* lookups are the only unscoped operations — they are the doors to a
// tenant scope, not a way around it.
type Store interface {
	// Migrate applies all pending migrations for the driver.
	Migrate(ctx context.Context) error

	// CreateTenant provisions a new tenant. ErrConflict if the subdomain is taken.
	CreateTenant(ctx context.Context, t Tenant) (Tenant, error)
	// TenantByID looks up a tenant by id.
	TenantByID(ctx context.Context, id string) (Tenant, error)
	// TenantBySubdomain resolves the default per-user subdomain to its tenant.
	TenantBySubdomain(ctx context.Context, subdomain string) (Tenant, error)
	// TenantByCustomDomain resolves a verified bring-your-own custom hostname to
	// its tenant. Host-string parsing (which of the two lookups to use) is the
	// caller's concern; storage stays free of base-domain policy.
	TenantByCustomDomain(ctx context.Context, hostname string) (Tenant, error)
	// ListTenants returns a page of all tenants with the unpaged total (the
	// instance-admin user-management browse, ADR-0009). An unscoped instance-level
	// read, the same class as CreateTenant.
	ListTenants(ctx context.Context, p Page) ([]Tenant, int, error)
	// SetTenantOAuthGoogle flips a tenant's Google-login toggle (ADR-0008 §6). It
	// is an instance-level tenant-config write (the same unscoped class as
	// CreateTenant), not a per-tenant data operation. ErrNotFound if the tenant is
	// absent.
	SetTenantOAuthGoogle(ctx context.Context, tenantID string, enabled bool) error

	// ForTenant returns a data-access handle bound to exactly one tenant. Every
	// repository reached through it filters and stamps tenant_id from t.ID; there
	// is no unscoped repository.
	ForTenant(t Tenant) TenantStore

	// DecayCandidates returns non-expired reservations on active, decaying lists
	// (decay_days > 0) across all tenants — the input to a decay sweep. This is a
	// trusted system-level read (the sweeper), the same class of unscoped
	// operation as Migrate; the transition it drives is applied tenant-scoped via
	// ForTenant. Each candidate carries its tenant id and the list's decay period.
	DecayCandidates(ctx context.Context) ([]DecayCandidate, error)

	// ExpiredMatchCandidates returns still-proposed matches created before `before`
	// across all tenants — the input to the co-buy match auto-expiry sweep (#101).
	// Like DecayCandidates it is a trusted system-level read (the same unscoped class
	// as Migrate); the dissolution it drives is applied tenant-scoped via ForTenant.
	ExpiredMatchCandidates(ctx context.Context, before time.Time) ([]MatchExpiryCandidate, error)

	// Ping verifies connectivity.
	Ping(ctx context.Context) error
	// Close releases the underlying connection pool.
	Close() error
}

// TenantStore hands out repositories already bound to one tenant. Because the
// binding is captured when the handle is created (not passed per call), no
// repository method can reach another tenant's data.
type TenantStore interface {
	Users() UserRepo
	Lists() ListRepo
	Items() ItemRepo
	Reservations() ReservationRepo
	Contributions() ContributionRepo
	Matches() MatchRepo
	Domains() DomainRepo
	OAuthIdentities() OAuthIdentityRepo
	PasswordResetTokens() PasswordResetTokenRepo
	EmailVerificationTokens() EmailVerificationTokenRepo
	AccessTokens() AccessTokenRepo
}

// UserRepo persists owners within the bound tenant.
type UserRepo interface {
	Create(ctx context.Context, u User) (User, error)
	Get(ctx context.Context, id string) (User, error)
	// ByUsername looks a user up by their per-tenant login handle, for password
	// authentication. Returns ErrNotFound when no user has that username.
	ByUsername(ctx context.Context, username string) (User, error)
	// ByEmail looks a user up by email within the tenant, backing OAuth link-only
	// account resolution (ADR-0008 §5): a verified Google email attaches to the
	// existing owner carrying it. Returns ErrNotFound when no user has that email
	// (the empty email never matches). If more than one user shares the email the
	// earliest-created is returned deterministically.
	ByEmail(ctx context.Context, email string) (User, error)
	// List returns a page of the tenant's users (admin user-management, ADR-0009),
	// with the unpaged total, ordered oldest-first.
	List(ctx context.Context, p Page) ([]User, int, error)
	// SetName updates a user's display name (#185), the one profile field the account
	// itself may edit. The caller resolves the blank-name-falls-back-to-email rule
	// before calling, so the stored value is always the intended display name.
	// ErrNotFound if the user is absent.
	SetName(ctx context.Context, userID, name string) error
	// SetRole updates a user's per-tenant role (ADR-0009). Callers enforce the
	// demotion-vs-list_owners precondition before calling. ErrNotFound if absent.
	SetRole(ctx context.Context, userID string, role UserRole) error
	// SetBanned sets/clears a user's ban flag (ADR-0009). ErrNotFound if absent.
	SetBanned(ctx context.Context, userID string, banned bool) error
	// SetAdmin sets/clears a user's instance-admin capability (ADR-0010). The CLI
	// grant is its bootstrap caller; ErrNotFound if the user is absent.
	SetAdmin(ctx context.Context, userID string, isAdmin bool) error
	// SetPasswordHash replaces a user's argon2id password credential and bumps its
	// credential_version in the same write (ADR-0011), so the mutation revokes all
	// prior sessions atomically. The caller supplies an already-hashed value.
	// ErrNotFound if the user is absent.
	SetPasswordHash(ctx context.Context, userID, passwordHash string) error
	// SetStatus updates a user's account lifecycle status (ADR-0012), e.g. flipping a
	// self-registered account from pending to active once it verifies its email.
	// ErrNotFound if the user is absent.
	SetStatus(ctx context.Context, userID, status string) error
	// ByOwnerKey resolves an owner by their public list-index key (#308), backing the
	// unauthenticated owner page. The empty key never matches — "" is the
	// not-yet-minted sentinel most accounts carry, so it must not resolve to one of
	// them. Returns ErrNotFound when no user holds the key.
	ByOwnerKey(ctx context.Context, ownerKey string) (User, error)
	// RotateOwnerKey mints a fresh owner key for a user, stores it, and returns it
	// (#308). Creating a first key and rotating an existing one are the same
	// operation — both replace whatever is stored — and rotation is therefore
	// revocation: the previous key stops resolving immediately, so an owner can
	// retire a link already in circulation. The key is generated here rather than by
	// the caller so it provably shares the share_slug generator and entropy
	// (ADR-0002 §9) instead of two packages agreeing to match by convention.
	// ErrNotFound if the user is absent.
	RotateOwnerKey(ctx context.Context, userID string) (string, error)
}

// ListRepo persists lists within the bound tenant. Ownership lives in a join table
// (list_owners); v1 enforces exactly one owner per list at Create, but the schema
// is multi-owner-capable (ADR-0005 §7).
type ListRepo interface {
	// Create persists a list owned by ownerID, atomically recording that ownership.
	// It enforces the v1 single-owner rule (the list is created with exactly one
	// owner). The List's own OwnerID field is ignored in favor of ownerID.
	Create(ctx context.Context, l List, ownerID string) (List, error)
	Get(ctx context.Context, id string) (List, error)
	// GetBySlug backs the public giver surface. It still resolves within the
	// bound tenant — the slug is unique per tenant.
	GetBySlug(ctx context.Context, shareSlug string) (List, error)
	// List returns the lists ownerID owns, resolved through the join table.
	List(ctx context.Context, ownerID string, p Page) ([]List, int, error)
	// ListedByOwner returns the lists ownerID has marked listed (visibility
	// 'public'), newest first, backing the owner page (#308). The visibility
	// predicate is applied in the query rather than by the caller: this read feeds an
	// unauthenticated surface and must carry share_slug to link through, so an
	// unlisted list's slug must never be loaded in the first place. It does not apply
	// the disabled/past-event rule — the caller does, through the same listDisabled
	// path the per-list public view answers 410 with.
	ListedByOwner(ctx context.Context, ownerID string, p Page) ([]List, error)
	Update(ctx context.Context, l List) (List, error)
	Delete(ctx context.Context, id string) error

	// IsOwner reports whether userID is an owner of listID (the owner-surface
	// authorization check). False for a nonexistent or non-owned list.
	IsOwner(ctx context.Context, listID, userID string) (bool, error)
	// Owners lists the user ids that own listID.
	Owners(ctx context.Context, listID string) ([]string, error)
	// AddOwner records userID as an owner of listID. In v1 it enforces the
	// single-owner rule, returning ErrConflict if the list already has an owner
	// (co-ownership is deferred to #25). Idempotent for the existing sole owner.
	AddOwner(ctx context.Context, listID, userID string) error
	// RemoveOwner removes userID as an owner of listID (no-op if absent).
	RemoveOwner(ctx context.Context, listID, userID string) error
}

// ItemRepo persists items within the bound tenant.
type ItemRepo interface {
	Create(ctx context.Context, it Item) (Item, error)
	// CreateMany inserts all items atomically in one transaction — either all are
	// created or none (the #26 import guarantee: no half-imported list on a DB error).
	CreateMany(ctx context.Context, items []Item) ([]Item, error)
	Get(ctx context.Context, id string) (Item, error)
	// ListByList returns one page of a list's items. archived selects whether
	// archived items are included; the total returned counts the same set the page
	// is drawn from, so a caller paginating an owner view and a caller rendering a
	// public list never disagree about how many items there are.
	ListByList(ctx context.Context, listID string, p Page, archived ArchivedFilter) ([]Item, int, error)
	Update(ctx context.Context, it Item) (Item, error)
	Delete(ctx context.Context, id string) error

	// ReservedQuantity sums active reservations on an item, so callers can derive
	// availability without an N+1 read.
	ReservedQuantity(ctx context.Context, itemID string) (int, error)
	// FundedAmount sums non-terminal contribution pledges on an item.
	FundedAmount(ctx context.Context, itemID string) (Money, error)

	// ReservedQuantitiesByList returns reserved quantity per item for every item
	// on a list, in one query — the batch form used to derive availability across
	// a whole list without N+1 reads. Items with no reservations are absent from
	// the map (treat as zero).
	ReservedQuantitiesByList(ctx context.Context, listID string) (map[string]int, error)
	// FundedAmountsByList returns funded amount per item for every item on a list,
	// in one query. Items with no contributions are absent from the map.
	FundedAmountsByList(ctx context.Context, listID string) (map[string]Money, error)

	// PreviewsByLists returns up to perList item previews per list, for every list
	// id given, in a single query — the batch form the dashboard summary uses to
	// render the card preview cluster (#207) without an N+1 read per card. Ordering
	// within a list follows the item display order (priority DESC, created_at, id),
	// so the previews match the list's own item order. Lists with no items are
	// absent from the map; an empty listIDs or perList <= 0 returns an empty map.
	PreviewsByLists(ctx context.Context, listIDs []string, perList int) (map[string][]ItemPreview, error)

	// Archive marks an item finished (#419), returning false if it was already
	// archived so a caller can tell a fresh archive from a repeat — the giver
	// notification and the decay stop should fire once, not on every retry.
	// Reversible via Unarchive.
	Archive(ctx context.Context, id string, at time.Time) (bool, error)
	// Unarchive returns an archived item to the list at time `at`, returning false
	// if it was not archived. The item becomes reservable again AND the decay
	// clocks on its live reservations restart from `at`.
	//
	// The restart is not incidental. The archive suspends a reservation's
	// candidacy for decay, never the wall clock the sweeper measures against, so
	// without it an item archived for longer than the decay period returns already
	// past it and its giver is chased — or, from reserver_notified, silently
	// expired — on the very next sweep, for time that passed while the item was
	// off the list and they could do nothing about it.
	Unarchive(ctx context.Context, id string, at time.Time) (bool, error)
}

// ReservationRepo persists reservations within the bound tenant.
type ReservationRepo interface {
	Create(ctx context.Context, r Reservation) (Reservation, error)
	// CreateWithinCapacity atomically inserts a reservation only if the item's
	// total reserved quantity would not exceed wantedQty; otherwise it returns
	// ErrCapacityExceeded (and ErrNotFound if the item is gone). The check and
	// insert run in one transaction with the item row locked, so concurrent
	// reservers cannot oversell.
	CreateWithinCapacity(ctx context.Context, r Reservation, wantedQty int) (Reservation, error)
	Get(ctx context.Context, id string) (Reservation, error)
	// ByTokenHash looks a reservation up by the hash of its capability token.
	ByTokenHash(ctx context.Context, tokenHash string) (Reservation, error)
	// ByDecayReleaseTokenHash / ByDecayKeepTokenHash look a reservation up by the
	// hash of its one-click release / keep token.
	ByDecayReleaseTokenHash(ctx context.Context, tokenHash string) (Reservation, error)
	ByDecayKeepTokenHash(ctx context.Context, tokenHash string) (Reservation, error)
	// ByConfirmTokenHash looks up an email_confirmed reservation by the hash of the
	// one-time confirmation token emailed to the giver at reserve. Empty hashes
	// never match (ADR-0007 §3).
	ByConfirmTokenHash(ctx context.Context, tokenHash string) (Reservation, error)
	ListByItem(ctx context.Context, itemID string) ([]Reservation, error)
	// ListByReserver returns a page of the reservations bound to an account — its
	// own "things I've reserved" dashboard (#20) — joined to each item + list for
	// display, newest first, live reservations only. Scoped by tenant +
	// reserver_user_id, so it never surfaces another account's reservation.
	ListByReserver(ctx context.Context, userID string, p Page) ([]ReserverReservation, int, error)
	Delete(ctx context.Context, id string) error

	// The decay transitions below are each row-locked and idempotent: they act
	// only if the reservation is still in the expected source state, returning
	// false (no error) otherwise — so concurrent sweeps/keeps/releases are safe
	// no-ops, and a caller must gate any email on a true return.

	// MarkReserverNotified moves active → reserver_notified, stamping state_at
	// and the minted keep/release token hashes.
	MarkReserverNotified(ctx context.Context, reservationID string, at time.Time, keepTokenHash, releaseTokenHash string) (bool, error)
	// MarkExpired moves reserver_notified → expired, leaving the token hashes in
	// place (a late click resolves to 410, not 404).
	MarkExpired(ctx context.Context, reservationID string, at time.Time) (bool, error)
	// ExpirePending moves pending_confirmation → expired when an email_confirmed
	// reservation's confirm-window elapses unconfirmed (ADR-0007 §3). Row-locked
	// single-winner; a no-op if it was already confirmed (active) or expired.
	ExpirePending(ctx context.Context, reservationID string, at time.Time) (bool, error)
	// ConfirmReservation moves pending_confirmation → active when the giver confirms
	// via the emailed token: it stamps email_confirmed_at and installs the freshly
	// minted capability-token hash (replacing the pending sentinel). Row-locked
	// single-winner; returns false (no error) if the reservation already moved off
	// pending_confirmation — so a double-confirm or a confirm racing the
	// confirm-window expiry is a safe no-op, and only the winner returns a token.
	ConfirmReservation(ctx context.Context, reservationID, capabilityTokenHash string, at time.Time) (bool, error)
	// Renew moves reserver_notified → active on a "keep" click: it resets the decay
	// clock (last_activity_at, state_at) and clears both one-click tokens.
	Renew(ctx context.Context, reservationID string, at time.Time) (bool, error)
}

// ContributionRepo persists co-buying pledges within the bound tenant.
type ContributionRepo interface {
	Create(ctx context.Context, c Contribution) (Contribution, error)
	// CreateWithinCapacity atomically inserts a contribution only if the item's
	// total non-terminal pledged amount would not exceed priceMinor; otherwise
	// ErrCapacityExceeded (ErrNotFound if the item is gone). Shares the item lock
	// with reserve so contribute cannot overfund under concurrency.
	CreateWithinCapacity(ctx context.Context, c Contribution, priceMinor int64) (Contribution, error)
	Get(ctx context.Context, id string) (Contribution, error)
	ByTokenHash(ctx context.Context, tokenHash string) (Contribution, error)
	// ByMatchActionTokenHash looks a contribution up by the hash of its scoped,
	// expiring match-action token (#96). Empty hashes never match.
	ByMatchActionTokenHash(ctx context.Context, tokenHash string) (Contribution, error)
	ListByItem(ctx context.Context, itemID string) ([]Contribution, error)
	// Update persists status and match linkage.
	Update(ctx context.Context, c Contribution) (Contribution, error)
	// SetMatchActionToken installs or clears (empty hash + nil expiry) the scoped
	// match-action token, touching only those two columns.
	SetMatchActionToken(ctx context.Context, id, tokenHash string, expiresAt *time.Time) error
	Delete(ctx context.Context, id string) error
}

// MatchRepo persists co-buying matches within the bound tenant.
type MatchRepo interface {
	Create(ctx context.Context, m Match) (Match, error)
	Get(ctx context.Context, id string) (Match, error)
	ListByItem(ctx context.Context, itemID string) ([]Match, error)
	// Update persists the match state transition.
	Update(ctx context.Context, m Match) (Match, error)
	// ConfirmContribution atomically marks one contribution confirmed within the
	// match and, if that leaves every contribution on the match confirmed while the
	// match is still proposed, transitions the match to both_confirmed — all under
	// the item row lock (the same lock reserve/contribute use), so concurrent
	// confirms serialize and the completion happens exactly once. completedNow is
	// true only for the call that performs the transition; contribs holds the
	// match's contributions (for the reveal) then, and is nil otherwise. The
	// returned Match carries the current state either way.
	ConfirmContribution(ctx context.Context, itemID, matchID, contributionID string) (m Match, contribs []Contribution, completedNow bool, err error)
	// ExpireIfProposed atomically tears down a match that is still proposed: it
	// drives the match to MatchExpired and every one of its contributions to
	// ContributionExpired (terminal, so the item frees for either track under #93),
	// and clears their scoped match-action tokens. It runs under the item row lock —
	// the same lock confirm/decline/reserve/contribute take — so a sweep racing a
	// confirm or decline is a single-winner: it returns false (no error, no change)
	// when the match already left the proposed state. itemID scopes the lock;
	// ErrNotFound if the match row is absent. The auto-expiry sweep is its only
	// caller (#101). Contribution match_id links are left in place for the audit
	// trail (symmetric with a declined contribution).
	ExpireIfProposed(ctx context.Context, itemID, matchID string, at time.Time) (bool, error)
}

// DomainRepo persists custom domains within the bound tenant.
type DomainRepo interface {
	Create(ctx context.Context, d Domain) (Domain, error)
	// CreateReclaimingExpired inserts the domain, first reclaiming an existing claim
	// on the same hostname when that claim is unverified and was created before
	// expiredBefore — freeing a hostname parked by an unverified squatter (the
	// add-time namespace DoS, ADR-0004 §4). A verified claim is never reclaimed. The
	// check + reclaim + insert are atomic under a row lock, so two concurrent adds
	// cannot both reclaim. A zero expiredBefore disables reclaiming (behaves like
	// Create). Returns ErrConflict when the hostname is held by a verified or
	// still-within-window claim.
	CreateReclaimingExpired(ctx context.Context, d Domain, expiredBefore time.Time) (Domain, error)
	Get(ctx context.Context, id string) (Domain, error)
	List(ctx context.Context) ([]Domain, error)
	Update(ctx context.Context, d Domain) (Domain, error)
	Delete(ctx context.Context, id string) error
}

// OAuthIdentityRepo persists external-identity links within the bound tenant
// (ADR-0008). Every method is tenant-scoped by construction, so a Google subject
// linked in one tenant is invisible to another — the tenant-scoped uniqueness
// invariant is enforced structurally, not by a global constraint.
type OAuthIdentityRepo interface {
	// Create records a new identity link. ErrConflict if (provider, subject) is
	// already linked within the tenant (the UNIQUE(tenant_id, provider, subject)
	// constraint).
	Create(ctx context.Context, oi OAuthIdentity) (OAuthIdentity, error)
	// ByProviderSubject resolves an already-linked identity by its stable provider
	// subject — the returning-login fast path. ErrNotFound if this subject is not
	// yet linked in the tenant.
	ByProviderSubject(ctx context.Context, provider OAuthProvider, subject string) (OAuthIdentity, error)
	// ByUserProvider returns the owner's existing link for a provider, if any. The
	// callback uses it to reject a second Google account attaching to an owner who
	// is already linked to a different subject (ADR-0008 §5). ErrNotFound if the
	// owner has no link for the provider.
	ByUserProvider(ctx context.Context, userID string, provider OAuthProvider) (OAuthIdentity, error)
}

// PasswordResetTokenRepo persists forgot-password reset tokens (ADR-0011 cut 3),
// tenant-scoped like every other repo.
type PasswordResetTokenRepo interface {
	// Create persists a minted reset token (hash + expiry). The raw token is never
	// stored — only its hash reaches here.
	Create(ctx context.Context, t PasswordResetToken) (PasswordResetToken, error)
	// ByHash resolves a token by its stored hash within the tenant. ErrNotFound if no
	// token has that hash. Expiry and used state are for the caller to check (in Go,
	// so the RFC3339Nano string column is never compared lexicographically).
	ByHash(ctx context.Context, tokenHash string) (PasswordResetToken, error)
	// MarkUsed atomically claims the token: it sets used_at only while it is still
	// NULL, so exactly one concurrent confirm can win. It reports whether this call
	// claimed the token (false = already used, the single-use guard). ErrNotFound if
	// the token id is absent in the tenant.
	MarkUsed(ctx context.Context, id string, usedAt time.Time) (claimed bool, err error)
	// ConfirmReset applies a confirmed password reset/establish atomically (#166): in
	// one transaction it sets the user's password hash (bumping credential_version, so
	// every existing session drops), activates the account if it is still pending, and
	// claims the token as the commit gate. If the token was already used (a concurrent
	// confirm won), nothing is written and it reports claimed=false — so the account
	// can never land in a partial state (password set + token consumed but still
	// pending). The caller reads the post-commit user state to issue the session.
	// It also revokes every personal access token the user holds, in the same
	// transaction (ADR-0016 §4), and reports how many it revoked.
	ConfirmReset(ctx context.Context, tokenID, userID, passwordHash string, usedAt time.Time) (claimed bool, tokensRevoked int64, err error)
}

// AccessTokenRepo persists personal access tokens (ADR-0016), tenant-scoped like
// every other repo. Expiry and revocation are checked in Go (AccessToken.ActiveAt),
// never by comparing the RFC3339Nano string columns in SQL.
type AccessTokenRepo interface {
	// Create persists a minted token (hash, last four characters, name, optional
	// expiry). The raw token is never stored. It counts the user's tokens that are
	// active at now while holding the user's row lock, and returns ErrTooManyTokens
	// if the user already has maxActive of them, so concurrent creations cannot
	// overshoot the limit. ErrNotFound if the user is not in the tenant.
	Create(ctx context.Context, t AccessToken, maxActive int, now time.Time) (AccessToken, error)
	// ByHash resolves a token by its stored hash within the tenant, whatever its
	// state. ErrNotFound if no token has that hash.
	ByHash(ctx context.Context, tokenHash string) (AccessToken, error)
	// ListByUser returns every token the user holds, newest first, including
	// revoked and expired ones so the settings screen can show them.
	ListByUser(ctx context.Context, userID string) ([]AccessToken, error)
	// Revoke revokes one of the user's tokens. It reports whether this call revoked
	// it (false = already revoked). ErrNotFound if the user holds no token with that
	// id, so one account can never revoke another's token.
	Revoke(ctx context.Context, userID, id string, at time.Time) (revoked bool, err error)
	// RevokeAllForUser revokes every token the user holds that is not yet revoked,
	// and reports how many it revoked.
	RevokeAllForUser(ctx context.Context, userID string, at time.Time) (int64, error)
	// TouchLastUsed records a use at the given instant, but only when the stored
	// last-used time is unset or at least minInterval older, so a busy client does
	// not turn every request into a write. It reports whether it wrote.
	TouchLastUsed(ctx context.Context, id string, at time.Time, minInterval time.Duration) (bool, error)
}

// EmailVerificationTokenRepo persists email self-registration verification tokens
// (ADR-0012), tenant-scoped like every other repo. Separate table from the
// password-reset tokens: same shape, distinct lifecycle (activate a pending
// account rather than reset a password).
type EmailVerificationTokenRepo interface {
	// Create persists a minted verification token (hash + expiry). The raw token is
	// never stored — only its hash reaches here.
	Create(ctx context.Context, t EmailVerificationToken) (EmailVerificationToken, error)
	// ByHash resolves a token by its stored hash within the tenant. ErrNotFound if no
	// token has that hash. Expiry and used state are for the caller to check (in Go,
	// so the RFC3339Nano string column is never compared lexicographically).
	ByHash(ctx context.Context, tokenHash string) (EmailVerificationToken, error)
	// MarkUsed atomically claims the token: it sets used_at only while it is still
	// NULL, so exactly one concurrent verify can win. It reports whether this call
	// claimed the token (false = already used, the single-use guard). ErrNotFound if
	// the token id is absent in the tenant.
	MarkUsed(ctx context.Context, id string, usedAt time.Time) (claimed bool, err error)
	// LatestByUser returns the most recently created verification token for the user
	// within the tenant (regardless of used/expired state). ErrNotFound if the user
	// has none. The resend-verification flow reads its CreatedAt for the anti-flood
	// guard.
	LatestByUser(ctx context.Context, userID string) (EmailVerificationToken, error)
	// DeleteByUser removes every verification token for the user within the tenant, so
	// a re-minted token fully replaces any prior outstanding one (single-use replace).
	// It is not an error if the user has no tokens.
	DeleteByUser(ctx context.Context, userID string) error
}
