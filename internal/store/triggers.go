package store

import "fmt"

const oplogNotSuppressed = `COALESCE((SELECT v FROM webdav_sync_meta WHERE k='oplog_suppress'), '0') <> '1'`

func (s *Store) initWebDAVTables() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS webdav_sync_meta (
			k TEXT PRIMARY KEY,
			v TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS webdav_oplog (
			seq INTEGER PRIMARY KEY AUTOINCREMENT,
			op_id TEXT NOT NULL DEFAULT '',
			hlc TEXT NOT NULL DEFAULT '',
			device_id TEXT NOT NULL DEFAULT '',
			entity_type TEXT NOT NULL,
			entity_key TEXT NOT NULL,
			op TEXT NOT NULL,
			library INTEGER NOT NULL DEFAULT 1,
			row_id INTEGER NOT NULL DEFAULT 0,
			payload TEXT NOT NULL DEFAULT '',
			base_payload TEXT NOT NULL DEFAULT '',
			pushed INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
		)`,
		`CREATE INDEX IF NOT EXISTS webdav_oplog_pending ON webdav_oplog(pushed, seq)`,
		`CREATE INDEX IF NOT EXISTS webdav_oplog_entity ON webdav_oplog(entity_type, entity_key, seq)`,
		`CREATE TABLE IF NOT EXISTS webdav_conflicts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			entity_type TEXT NOT NULL,
			entity_key TEXT NOT NULL,
			field TEXT NOT NULL DEFAULT '',
			local_device TEXT NOT NULL DEFAULT '',
			remote_device TEXT NOT NULL DEFAULT '',
			local_hlc TEXT NOT NULL DEFAULT '',
			remote_hlc TEXT NOT NULL DEFAULT '',
			winner TEXT NOT NULL DEFAULT '',
			local_value TEXT NOT NULL DEFAULT '',
			remote_value TEXT NOT NULL DEFAULT '',
			local_payload TEXT NOT NULL DEFAULT '',
			remote_payload TEXT NOT NULL DEFAULT '',
			resolved INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
			resolved_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS webdav_conflicts_entity ON webdav_conflicts(entity_type, entity_key)`,
		`CREATE INDEX IF NOT EXISTS webdav_conflicts_resolved ON webdav_conflicts(resolved, id)`,
		`CREATE TABLE IF NOT EXISTS webdav_base_state (
			lib TEXT NOT NULL,
			entity_type TEXT NOT NULL,
			entity_key TEXT NOT NULL,
			payload TEXT NOT NULL DEFAULT '{}',
			updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
			PRIMARY KEY(lib, entity_type, entity_key)
		)`,
	}
	for _, stmt := range stmts {
		if err := s.Exec(stmt); err != nil {
			return fmt.Errorf("webdav tables: %w", err)
		}
	}
	return nil
}

// initWebDAVTriggers installs idempotent SQLite change-capture triggers.
// Triggers contain "BEGIN ... END;" and therefore MUST be executed as whole
// statements here rather than placed in schema.sql (which store.Open splits on ';').
func (s *Store) initWebDAVTriggers() error {
	itemTypeCaseNew := `CASE NEW.type WHEN 'note' THEN 'note' WHEN 'annotation' THEN 'annotation' ELSE 'item' END`
	itemTypeCaseOld := `CASE OLD.type WHEN 'note' THEN 'note' WHEN 'annotation' THEN 'annotation' ELSE 'item' END`
	itemTypeLookup := func(idExpr string) string {
		return fmt.Sprintf(`(SELECT CASE type WHEN 'note' THEN 'note' WHEN 'annotation' THEN 'annotation' ELSE 'item' END FROM items WHERE id=%s)`, idExpr)
	}

	triggers := []string{
		// items
		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_items_insert
			AFTER INSERT ON items
			WHEN %s
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES(%s, NEW.key, 'upsert', NEW.library, NEW.id);
			END`, oplogNotSuppressed, itemTypeCaseNew),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_items_update
			AFTER UPDATE ON items
			WHEN %s AND (
				OLD.key <> NEW.key OR
				OLD.library <> NEW.library OR
				OLD.type <> NEW.type OR
				OLD.parent <> NEW.parent OR
				OLD.parent_key <> NEW.parent_key OR
				OLD.deleted <> NEW.deleted OR
				OLD.added <> NEW.added OR
				OLD.modified <> NEW.modified OR
				OLD.title <> NEW.title OR
				OLD.creators_sort <> NEW.creators_sort OR
				OLD.date <> NEW.date OR
				OLD.listable <> NEW.listable
			)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES(%s, NEW.key, 'upsert', NEW.library, NEW.id);
			END`, oplogNotSuppressed, itemTypeCaseNew),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_items_delete
			AFTER DELETE ON items
			WHEN %s
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id, payload)
				VALUES(%s, OLD.key, 'delete', OLD.library, OLD.id, json_object('key', OLD.key));
			END`, oplogNotSuppressed, itemTypeCaseOld),

		// fields -> parent item upsert
		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_fields_insert
			AFTER INSERT ON fields
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES(%s, (SELECT key FROM items WHERE id=NEW.item), 'upsert', (SELECT library FROM items WHERE id=NEW.item), NEW.item);
			END`, oplogNotSuppressed, itemTypeLookup("NEW.item")),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_fields_update
			AFTER UPDATE ON fields
			WHEN %s AND (OLD.val <> NEW.val OR OLD.name <> NEW.name) AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES(%s, (SELECT key FROM items WHERE id=NEW.item), 'upsert', (SELECT library FROM items WHERE id=NEW.item), NEW.item);
			END`, oplogNotSuppressed, itemTypeLookup("NEW.item")),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_fields_delete
			AFTER DELETE ON fields
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=OLD.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES(%s, (SELECT key FROM items WHERE id=OLD.item), 'upsert', (SELECT library FROM items WHERE id=OLD.item), OLD.item);
			END`, oplogNotSuppressed, itemTypeLookup("OLD.item")),

		// creators -> parent item upsert
		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_creators_insert
			AFTER INSERT ON creators
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES(%s, (SELECT key FROM items WHERE id=NEW.item), 'upsert', (SELECT library FROM items WHERE id=NEW.item), NEW.item);
			END`, oplogNotSuppressed, itemTypeLookup("NEW.item")),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_creators_update
			AFTER UPDATE ON creators
			WHEN %s AND (
				COALESCE(OLD.first,'') <> COALESCE(NEW.first,'') OR
				COALESCE(OLD.last,'') <> COALESCE(NEW.last,'') OR
				COALESCE(OLD.mode,0) <> COALESCE(NEW.mode,0) OR
				COALESCE(OLD.role,'') <> COALESCE(NEW.role,'') OR
				OLD.ord <> NEW.ord
			) AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES(%s, (SELECT key FROM items WHERE id=NEW.item), 'upsert', (SELECT library FROM items WHERE id=NEW.item), NEW.item);
			END`, oplogNotSuppressed, itemTypeLookup("NEW.item")),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_creators_delete
			AFTER DELETE ON creators
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=OLD.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES(%s, (SELECT key FROM items WHERE id=OLD.item), 'upsert', (SELECT library FROM items WHERE id=OLD.item), OLD.item);
			END`, oplogNotSuppressed, itemTypeLookup("OLD.item")),

		// tags -> tag entity
		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_tags_insert
			AFTER INSERT ON tags
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id, payload)
				VALUES(
					'tag',
					(SELECT key FROM items WHERE id=NEW.item) || ':' || NEW.name,
					'upsert',
					(SELECT library FROM items WHERE id=NEW.item),
					NEW.item,
					json_object('itemKey', (SELECT key FROM items WHERE id=NEW.item), 'tag', NEW.name, 'type', NEW.type)
				);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_tags_update
			AFTER UPDATE ON tags
			WHEN %s AND (OLD.name <> NEW.name OR OLD.type <> NEW.type) AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id, payload)
				VALUES(
					'tag',
					(SELECT key FROM items WHERE id=NEW.item) || ':' || NEW.name,
					'upsert',
					(SELECT library FROM items WHERE id=NEW.item),
					NEW.item,
					json_object('itemKey', (SELECT key FROM items WHERE id=NEW.item), 'tag', NEW.name, 'type', NEW.type)
				);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_tags_delete
			AFTER DELETE ON tags
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=OLD.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id, payload)
				VALUES(
					'tag',
					(SELECT key FROM items WHERE id=OLD.item) || ':' || OLD.name,
					'delete',
					(SELECT library FROM items WHERE id=OLD.item),
					OLD.item,
					json_object('itemKey', (SELECT key FROM items WHERE id=OLD.item), 'tag', OLD.name, 'type', OLD.type)
				);
			END`, oplogNotSuppressed),

		// collections
		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_collections_insert
			AFTER INSERT ON collections
			WHEN %s
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES('collection', COALESCE(NULLIF(NEW.key,''), CAST(NEW.id AS TEXT)), 'upsert', COALESCE(NEW.library, 1), NEW.id);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_collections_update
			AFTER UPDATE ON collections
			WHEN %s AND (
				COALESCE(OLD.key,'') <> COALESCE(NEW.key,'') OR
				COALESCE(OLD.library,1) <> COALESCE(NEW.library,1) OR
				COALESCE(OLD.name,'') <> COALESCE(NEW.name,'') OR
				OLD.parent <> NEW.parent OR
				COALESCE(OLD.parent_key,'') <> COALESCE(NEW.parent_key,'')
			)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES('collection', COALESCE(NULLIF(NEW.key,''), CAST(NEW.id AS TEXT)), 'upsert', COALESCE(NEW.library, 1), NEW.id);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_collections_delete
			AFTER DELETE ON collections
			WHEN %s
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id, payload)
				VALUES(
					'collection',
					COALESCE(NULLIF(OLD.key,''), CAST(OLD.id AS TEXT)),
					'delete',
					COALESCE(OLD.library, 1),
					OLD.id,
					json_object('key', COALESCE(NULLIF(OLD.key,''), CAST(OLD.id AS TEXT)))
				);
			END`, oplogNotSuppressed),

		// collection_items -> item membership upsert
		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_collection_items_insert
			AFTER INSERT ON collection_items
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES(%s, (SELECT key FROM items WHERE id=NEW.item), 'upsert', (SELECT library FROM items WHERE id=NEW.item), NEW.item);
			END`, oplogNotSuppressed, itemTypeLookup("NEW.item")),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_collection_items_update
			AFTER UPDATE ON collection_items
			WHEN %s AND (OLD.coll <> NEW.coll OR OLD.ord <> NEW.ord) AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES(%s, (SELECT key FROM items WHERE id=NEW.item), 'upsert', (SELECT library FROM items WHERE id=NEW.item), NEW.item);
			END`, oplogNotSuppressed, itemTypeLookup("NEW.item")),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_collection_items_delete
			AFTER DELETE ON collection_items
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=OLD.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES(%s, (SELECT key FROM items WHERE id=OLD.item), 'upsert', (SELECT library FROM items WHERE id=OLD.item), OLD.item);
			END`, oplogNotSuppressed, itemTypeLookup("OLD.item")),

		// notes
		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_notes_insert
			AFTER INSERT ON notes
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES('note', (SELECT key FROM items WHERE id=NEW.item), 'upsert', (SELECT library FROM items WHERE id=NEW.item), NEW.item);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_notes_update
			AFTER UPDATE ON notes
			WHEN %s AND (
				OLD.parent <> NEW.parent OR
				COALESCE(OLD.title,'') <> COALESCE(NEW.title,'') OR
				COALESCE(OLD.html,'') <> COALESCE(NEW.html,'')
			) AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES('note', (SELECT key FROM items WHERE id=NEW.item), 'upsert', (SELECT library FROM items WHERE id=NEW.item), NEW.item);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_notes_delete
			AFTER DELETE ON notes
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=OLD.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES('note', (SELECT key FROM items WHERE id=OLD.item), 'upsert', (SELECT library FROM items WHERE id=OLD.item), OLD.item);
			END`, oplogNotSuppressed),

		// annotations
		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_annotations_insert
			AFTER INSERT ON annotations
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES('annotation', (SELECT key FROM items WHERE id=NEW.item), 'upsert', (SELECT library FROM items WHERE id=NEW.item), NEW.item);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_annotations_update
			AFTER UPDATE ON annotations
			WHEN %s AND (
				OLD.parent <> NEW.parent OR
				COALESCE(OLD.type,0) <> COALESCE(NEW.type,0) OR
				COALESCE(OLD.author,'') <> COALESCE(NEW.author,'') OR
				COALESCE(OLD.text,'') <> COALESCE(NEW.text,'') OR
				COALESCE(OLD.comment,'') <> COALESCE(NEW.comment,'') OR
				COALESCE(OLD.color,'') <> COALESCE(NEW.color,'') OR
				COALESCE(OLD.page,'') <> COALESCE(NEW.page,'') OR
				COALESCE(OLD.sort,'') <> COALESCE(NEW.sort,'') OR
				COALESCE(OLD.position,'') <> COALESCE(NEW.position,'') OR
				COALESCE(OLD.external,0) <> COALESCE(NEW.external,0)
			) AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES('annotation', (SELECT key FROM items WHERE id=NEW.item), 'upsert', (SELECT library FROM items WHERE id=NEW.item), NEW.item);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_annotations_delete
			AFTER DELETE ON annotations
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=OLD.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES('annotation', (SELECT key FROM items WHERE id=OLD.item), 'upsert', (SELECT library FROM items WHERE id=OLD.item), OLD.item);
			END`, oplogNotSuppressed),

		// attachments -> parent attachment item upsert
		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_attachments_insert
			AFTER INSERT ON attachments
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES('item', (SELECT key FROM items WHERE id=NEW.item), 'upsert', (SELECT library FROM items WHERE id=NEW.item), NEW.item);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_attachments_update
			AFTER UPDATE ON attachments
			WHEN %s AND (
				OLD.parent <> NEW.parent OR
				COALESCE(OLD.link_mode,'') <> COALESCE(NEW.link_mode,'') OR
				COALESCE(OLD.content_type,'') <> COALESCE(NEW.content_type,'') OR
				COALESCE(OLD.path,'') <> COALESCE(NEW.path,'') OR
				COALESCE(OLD.hash,'') <> COALESCE(NEW.hash,'') OR
				COALESCE(OLD.mtime,0) <> COALESCE(NEW.mtime,0)
			) AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES('item', (SELECT key FROM items WHERE id=NEW.item), 'upsert', (SELECT library FROM items WHERE id=NEW.item), NEW.item);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_attachments_delete
			AFTER DELETE ON attachments
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=OLD.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id)
				VALUES('item', (SELECT key FROM items WHERE id=OLD.item), 'upsert', (SELECT library FROM items WHERE id=OLD.item), OLD.item);
			END`, oplogNotSuppressed),

		// relations
		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_relations_insert
			AFTER INSERT ON relations
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id, payload)
				VALUES(
					'relation',
					(SELECT key FROM items WHERE id=NEW.item) || '|' || NEW.predicate || '|' || NEW.object,
					'upsert',
					(SELECT library FROM items WHERE id=NEW.item),
					NEW.item,
					json_object('itemKey', (SELECT key FROM items WHERE id=NEW.item), 'predicate', NEW.predicate, 'object', NEW.object)
				);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_relations_update
			AFTER UPDATE ON relations
			WHEN %s AND (OLD.predicate <> NEW.predicate OR OLD.object <> NEW.object) AND EXISTS (SELECT 1 FROM items WHERE id=NEW.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id, payload)
				VALUES(
					'relation',
					(SELECT key FROM items WHERE id=NEW.item) || '|' || NEW.predicate || '|' || NEW.object,
					'upsert',
					(SELECT library FROM items WHERE id=NEW.item),
					NEW.item,
					json_object('itemKey', (SELECT key FROM items WHERE id=NEW.item), 'predicate', NEW.predicate, 'object', NEW.object)
				);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_relations_delete
			AFTER DELETE ON relations
			WHEN %s AND EXISTS (SELECT 1 FROM items WHERE id=OLD.item)
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id, payload)
				VALUES(
					'relation',
					(SELECT key FROM items WHERE id=OLD.item) || '|' || OLD.predicate || '|' || OLD.object,
					'delete',
					(SELECT library FROM items WHERE id=OLD.item),
					OLD.item,
					json_object('itemKey', (SELECT key FROM items WHERE id=OLD.item), 'predicate', OLD.predicate, 'object', OLD.object)
				);
			END`, oplogNotSuppressed),

		// deleted (trash tombstones)
		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_deleted_insert
			AFTER INSERT ON deleted
			WHEN %s
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id, payload)
				VALUES(
					'deleted',
					NEW.object || ':' || COALESCE(NULLIF(NEW.key,''), CAST(NEW.id AS TEXT)),
					'upsert',
					COALESCE((SELECT library FROM items WHERE id=NEW.id), 1),
					NEW.id,
					json_object('object', NEW.object, 'id', NEW.id, 'key', COALESCE(NEW.key,''), 'date', COALESCE(NEW.date,''))
				);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_deleted_update
			AFTER UPDATE ON deleted
			WHEN %s AND (COALESCE(OLD.key,'') <> COALESCE(NEW.key,'') OR COALESCE(OLD.date,'') <> COALESCE(NEW.date,''))
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id, payload)
				VALUES(
					'deleted',
					NEW.object || ':' || COALESCE(NULLIF(NEW.key,''), CAST(NEW.id AS TEXT)),
					'upsert',
					COALESCE((SELECT library FROM items WHERE id=NEW.id), 1),
					NEW.id,
					json_object('object', NEW.object, 'id', NEW.id, 'key', COALESCE(NEW.key,''), 'date', COALESCE(NEW.date,''))
				);
			END`, oplogNotSuppressed),

		fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS trg_webdav_deleted_delete
			AFTER DELETE ON deleted
			WHEN %s
			BEGIN
				INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id, payload)
				VALUES(
					'deleted',
					OLD.object || ':' || COALESCE(NULLIF(OLD.key,''), CAST(OLD.id AS TEXT)),
					'delete',
					COALESCE((SELECT library FROM items WHERE id=OLD.id), 1),
					OLD.id,
					json_object('object', OLD.object, 'id', OLD.id, 'key', COALESCE(OLD.key,''), 'date', COALESCE(OLD.date,''))
				);
			END`, oplogNotSuppressed),
	}

	for _, stmt := range triggers {
		if err := s.Exec(stmt); err != nil {
			return fmt.Errorf("webdav triggers: %w", err)
		}
	}
	return nil
}
