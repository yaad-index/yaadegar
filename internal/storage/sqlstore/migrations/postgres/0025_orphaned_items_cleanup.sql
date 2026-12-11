-- Orphaned items cleanup (#487).
--
-- Deleting a list used to remove only the list and its ownership rows. Its items
-- stayed behind with a list_id that no longer resolves, and so did the
-- reservations, contributions and matches on those items. Nothing in the API can
-- reach such rows: every read of an item goes through its list. A list delete is
-- now refused while the list has items, so no new orphans arise this way; this
-- removes any an instance already holds.
--
-- An item is orphaned when no list in its own tenant has its list_id. Its
-- dependents go first, so each statement can still find them through the item.
-- A match's links go with the match: a match and the pledges it links are always
-- on the same item.
-- On an instance with no orphans every statement deletes nothing.

DELETE FROM match_contributions
 WHERE match_id IN (
        SELECT m.id FROM matches m
          JOIN items i ON i.tenant_id = m.tenant_id AND i.id = m.item_id
         WHERE NOT EXISTS (SELECT 1 FROM lists l
                            WHERE l.tenant_id = i.tenant_id AND l.id = i.list_id));

DELETE FROM matches
 WHERE item_id IN (
        SELECT i.id FROM items i
         WHERE NOT EXISTS (SELECT 1 FROM lists l
                            WHERE l.tenant_id = i.tenant_id AND l.id = i.list_id));

DELETE FROM contributions
 WHERE item_id IN (
        SELECT i.id FROM items i
         WHERE NOT EXISTS (SELECT 1 FROM lists l
                            WHERE l.tenant_id = i.tenant_id AND l.id = i.list_id));

DELETE FROM reservations
 WHERE item_id IN (
        SELECT i.id FROM items i
         WHERE NOT EXISTS (SELECT 1 FROM lists l
                            WHERE l.tenant_id = i.tenant_id AND l.id = i.list_id));

DELETE FROM items
 WHERE NOT EXISTS (SELECT 1 FROM lists l
                    WHERE l.tenant_id = items.tenant_id AND l.id = items.list_id);
