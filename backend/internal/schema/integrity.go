// Source: docklet-next/docs/design/sqlite-database.md
// Revision: b3607be5144101152c8eb7738d389e8c73986fba
// Retrieved: 2026-10-16
// License: Apache-2.0 AND BSD-3-Clause
// Deviations: Empty-model schema generation using the ported retained integrity inventory; M17 explicit WITHOUT ROWID table options; M25 post-baseline triggers.

package schema

import (
	"embed"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"slices"
	"strings"
)

//go:embed retained_integrity.json
var integrityFS embed.FS

type columnRule struct {
	Check   string  `json:"check"`
	Table   string  `json:"table"`
	Column  string  `json:"column"`
	NotNull bool    `json:"notNull"`
	Default *string `json:"default"`
}
type integrityRules struct {
	Columns      []columnRule
	Constraints  map[string][]string
	Indexes      []string
	WithoutRowID []string
	// PostBaselineTriggers come from forward migrations after 001; the frozen
	// baseline generation never creates them.
	PostBaselineTriggers []string
	// DroppedConstraints are part of the frozen baseline and removed by a forward migration.
	DroppedConstraints map[string][]string
}

// ApplyIntegrity is development-only: it refuses data and rebuilds empty model
// tables with the independently retained constraints before producing a baseline.
func ApplyIntegrity(db *gorm.DB) error { return applyIntegrity(db, Models(), true) }

// ApplyBaselineIntegrity uses only the frozen baseline models for JSON constraints.
func ApplyBaselineIntegrity(db *gorm.DB) error { return applyIntegrity(db, BaselineModels(), false) }

func applyIntegrity(db *gorm.DB, models []any, postBaseline bool) error {
	data, err := integrityFS.ReadFile("retained_integrity.json")
	if err != nil {
		return err
	}
	var rules integrityRules
	if err = json.Unmarshal(data, &rules); err != nil {
		return err
	}
	if postBaseline {
		for table, dropped := range rules.DroppedConstraints {
			rules.Constraints[table] = slices.DeleteFunc(rules.Constraints[table], func(rule string) bool { return slices.Contains(dropped, rule) })
		}
	}
	tables, err := db.Migrator().GetTables()
	if err != nil {
		return err
	}
	for _, table := range tables {
		if strings.HasPrefix(table, "sqlite_") {
			continue
		}
		var count int64
		if err = db.Table(table).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("integrity generation requires empty tables")
		}
	}
	if err = db.Exec("PRAGMA foreign_keys=OFF").Error; err != nil {
		return err
	}
	defer db.Exec("PRAGMA foreign_keys=ON")
	for _, table := range tables {
		if strings.HasPrefix(table, "sqlite_") {
			continue
		}
		if err = rebuildEmpty(db, table, rules, models); err != nil {
			return err
		}
	}
	for _, statement := range rules.Indexes {
		// Future-model indexes must not change generation of the frozen baseline.
		_, target, ok := strings.Cut(statement, " ON ")
		if !ok {
			return fmt.Errorf("invalid integrity index: missing target")
		}
		target, _, _ = strings.Cut(target, "(")
		target = strings.Trim(strings.TrimSpace(target), "\"`")
		present := false
		for _, table := range tables {
			present = present || table == target
		}
		if !present {
			continue
		}
		statement = strings.Replace(statement, " INDEX ", " INDEX IF NOT EXISTS ", 1)
		if err = db.Exec(statement).Error; err != nil {
			return err
		}
	}
	if !postBaseline {
		return nil
	}
	for _, statement := range rules.PostBaselineTriggers {
		if err = db.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

type column struct {
	CID       int
	Name      string
	Type      string
	Notnull   int
	DfltValue *string
	PK        int
}

func rebuildEmpty(db *gorm.DB, table string, rules integrityRules, models []any) error {
	var columns []column
	if err := db.Raw("PRAGMA table_info(" + quote(table) + ")").Scan(&columns).Error; err != nil {
		return err
	}
	var original string
	if err := db.Raw("SELECT sql FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&original).Error; err != nil {
		return err
	}
	var indexes []string
	if err := db.Raw("SELECT sql FROM sqlite_master WHERE type='index' AND tbl_name=? AND sql IS NOT NULL", table).Scan(&indexes).Error; err != nil {
		return err
	}
	pk := []string{}
	definitions := []string{}
	for _, c := range columns {
		if c.PK != 0 {
			pk = append(pk, quote(c.Name))
		}
	}
	for _, c := range columns {
		rule := columnRule{}
		for _, candidate := range rules.Columns {
			if candidate.Table == table && candidate.Column == c.Name {
				rule = candidate
				break
			}
		}
		def := quote(c.Name) + " " + c.Type
		if len(pk) == 1 && c.PK != 0 && strings.EqualFold(c.Type, "integer") {
			def += " PRIMARY KEY"
			if strings.Contains(original, "AUTOINCREMENT") {
				def += " AUTOINCREMENT"
			}
		}
		if c.Notnull != 0 || rule.NotNull {
			def += " NOT NULL"
		}
		value := c.DfltValue
		if rule.Default != nil {
			value = rule.Default
		}
		if value != nil {
			def += " DEFAULT " + *value
		}
		if rule.Check != "" {
			def += " " + rule.Check
		}
		definitions = append(definitions, def)
	}
	if len(pk) > 0 && !(len(pk) == 1 && strings.Contains(strings.Join(definitions, ","), " PRIMARY KEY")) {
		definitions = append(definitions, "PRIMARY KEY ("+strings.Join(pk, ",")+")")
	}
	definitions = append(definitions, rules.Constraints[table]...)
	// JSON fields retain SQL NULL separately from valid JSON null, arrays and objects.
	for _, model := range models {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(model); err != nil {
			return err
		}
		if stmt.Table != table {
			continue
		}
		for _, field := range stmt.Schema.Fields {
			name := field.FieldType.Name()
			if field.Serializer != nil || name == "JSON" || name == "StringSlice" || name == "OutputLines" || name == "EnvironmentUpdateResults" {
				definitions = append(definitions, "CHECK ("+quote(field.DBName)+" IS NULL OR json_valid("+quote(field.DBName)+"))")
			}
		}
	}
	if err := db.Exec("DROP TABLE " + quote(table)).Error; err != nil {
		return err
	}
	suffix := ""
	for _, name := range rules.WithoutRowID {
		if name == table {
			suffix = " WITHOUT ROWID"
			break
		}
	}
	if err := db.Exec("CREATE TABLE " + quote(table) + " (" + strings.Join(definitions, ",") + ")" + suffix).Error; err != nil {
		return err
	}
	for _, index := range indexes {
		if err := db.Exec(index).Error; err != nil {
			return err
		}
	}
	return nil
}
func quote(value string) string { return `"` + strings.ReplaceAll(value, `"`, `""`) + `"` }
