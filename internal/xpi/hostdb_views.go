package xpi

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
)

type libraryDBPath interface {
	DBPath() string
}

const dbLibViews = `
CREATE TEMP VIEW items AS SELECT i.id AS itemID, t.id AS itemTypeID, i.added AS dateAdded, i.modified AS dateModified,
  i.modified AS clientDateModified, i.library AS libraryID, i.key AS key, i.version AS version, i.synced AS synced
  FROM main.items i LEFT JOIN temp.xpi_item_types t ON t.name=i.type;
CREATE TEMP VIEW itemData AS SELECT f.item AS itemID, z.id AS fieldID, f.rowid AS valueID
  FROM main.fields f JOIN temp.xpi_fields z ON z.name=f.name;
CREATE TEMP VIEW itemDataValues AS SELECT f.rowid AS valueID,
  CASE WHEN f.name='date' THEN ifnull((SELECT nullif(date,'') FROM main.items WHERE id=f.item), f.val) ELSE f.val END AS value
  FROM main.fields f;
CREATE TEMP VIEW deletedItems AS SELECT id AS itemID, modified AS dateDeleted FROM main.items WHERE deleted<>0;
CREATE TEMP VIEW creators AS SELECT item*65536+ord AS creatorID, ifnull(first,'') AS firstName, ifnull(last,'') AS lastName,
  ifnull(mode,0) AS fieldMode FROM main.creators;
CREATE TEMP VIEW itemCreators AS SELECT c.item AS itemID, c.item*65536+c.ord AS creatorID, z.id AS creatorTypeID, c.ord AS orderIndex
  FROM main.creators c JOIN temp.xpi_creator_types z ON z.name=c.role;
CREATE TEMP VIEW itemAttachments AS SELECT item AS itemID, nullif(parent,0) AS parentItemID, link_mode AS linkMode,
  content_type AS contentType, NULL AS charsetID, path AS path, sync_state AS syncState, mtime AS storageModTime, hash AS storageHash
  FROM main.attachments;
`

func dbSchemaRows(key string) string {
	list, _ := dataSchemaTables()[key].([]any)
	parts := make([]string, 0, len(list))
	for _, v := range list {
		m, _ := v.(map[string]any)
		name, _ := m["name"].(string)
		if name == "" {
			continue
		}
		parts = append(parts, fmt.Sprintf("('%s',%v)", strings.ReplaceAll(name, "'", "''"), m["id"]))
	}
	return strings.Join(parts, ",")
}

var (
	dbLibraryWord   = regexp.MustCompile(`(?i)\b(items|itemData|itemDataValues|deletedItems|creators|itemCreators|itemAttachments)\b`)
	dbStringLiteral = regexp.MustCompile(`'(?:[^']|'')*'`)
)

func dbIsLibraryTable(name string) bool {
	return dbLibraryWord.FindString(name) == name && name != ""
}

func dbTouchesLibrary(sql string) bool {
	return dbLibraryWord.MatchString(dbStringLiteral.ReplaceAllString(sql, "''"))
}

func (h *dbHandle) closeLibLocked() {
	if h.lib != nil {
		h.lib.Close()
		h.lib = nil
	}
}

func (h *dbHandle) libLocked() *sqlite.DB {
	if h.lib != nil {
		return h.lib
	}
	if h.key != "zotero" || h.p == nil || h.p.lib == nil {
		return nil
	}
	src, ok := h.p.lib.(libraryDBPath)
	if !ok {
		return nil
	}
	path := src.DBPath()
	if path == "" {
		return nil
	}
	ctx := context.Background()
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: dbBusyTimeout})
	if err != nil {
		h.p.logError("xpi: 打开文库只读连接失败: " + err.Error())
		return nil
	}
	if err := dbInstallViews(ctx, db); err != nil {
		h.p.logError("xpi: 建 Zotero 兼容视图失败: " + err.Error())
		db.Close()
		return nil
	}
	h.lib = db
	return db
}

func dbInstallViews(ctx context.Context, db *sqlite.DB) error {
	for _, t := range []struct{ table, key string }{
		{"xpi_item_types", "Types"},
		{"xpi_fields", "Fields"},
		{"xpi_creator_types", "CreatorTypes"},
	} {
		if _, err := db.Execute(ctx, fmt.Sprintf(`CREATE TEMP TABLE %s(name TEXT PRIMARY KEY, id INTEGER)`, t.table)); err != nil {
			return err
		}
		if rows := dbSchemaRows(t.key); rows != "" {
			if _, err := db.Execute(ctx, fmt.Sprintf(`INSERT INTO temp.%s(name,id) VALUES %s`, t.table, rows)); err != nil {
				return err
			}
		}
	}
	for _, q := range strings.Split(dbLibViews, ";") {
		if q = strings.TrimSpace(q); q == "" {
			continue
		}
		if _, err := db.Execute(ctx, q); err != nil {
			return err
		}
	}
	return nil
}
