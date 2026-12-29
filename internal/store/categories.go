package store

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Category has a list of sub-categories, or uses the list of another category.
// Discs hold plain names, so a disc may also have a category that is not here.
type Category struct {
	ID       int64         `json:"id"`
	Name     string        `json:"name"`
	SameAs   int64         `json:"sameAs"` // 0: Subs is its own list
	Subs     []Subcategory `json:"subs"`   // of SameAs, when that is set
	Original bool          `json:"original"`
}

type Subcategory struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// The list of Discware Lite 1.6. Its "DVD/VCD" is "DVD" here, the name
// MyDiscgear used later, and Blu-ray shares that list.
//
//go:embed categories.json
var categoriesJSON []byte

type original struct {
	Name   string   `json:"name"`
	SameAs string   `json:"sameAs"`
	Subs   []string `json:"subs"`
}

var originals []original

func init() {
	if err := json.Unmarshal(categoriesJSON, &originals); err != nil {
		panic(fmt.Sprintf("embedded categories.json: %v", err)) // a build defect
	}
}

func originalOf(name string) (original, bool) {
	i := slices.IndexFunc(originals, func(o original) bool { return strings.EqualFold(o.Name, name) })
	if i < 0 {
		return original{}, false
	}
	return originals[i], true
}

// Categories returns every category by name.
func (s *Store) Categories(ctx context.Context) ([]Category, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT c.id, c.name, COALESCE(c.same_as, 0), COALESCE(s.id, 0), COALESCE(s.name, '')
FROM categories c LEFT JOIN subcategories s ON s.category_id = COALESCE(c.same_as, c.id) ORDER BY c.name, s.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Category{}
	for rows.Next() {
		var c Category
		var sub Subcategory
		if err := rows.Scan(&c.ID, &c.Name, &c.SameAs, &sub.ID, &sub.Name); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != c.ID {
			c.Subs = []Subcategory{}
			_, c.Original = originalOf(c.Name)
			out = append(out, c)
		}
		if last := &out[len(out)-1]; sub.ID != 0 {
			last.Subs = append(last.Subs, sub)
		}
	}
	return out, rows.Err()
}

func (s *Store) category(ctx context.Context, id int64) (Category, []Category, error) {
	all, err := s.Categories(ctx)
	if err != nil {
		return Category{}, nil, err
	}
	i := slices.IndexFunc(all, func(c Category) bool { return c.ID == id })
	if i < 0 {
		return Category{}, all, ErrNotFound
	}
	return all[i], all, nil
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", invalid("enter a name")
	}
	if len([]rune(name)) > 200 {
		return "", invalid("that name is too long")
	}
	return name, nil
}

func link(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// SaveCategory creates or updates a category. A new name is also given to the
// discs that have the old one. It returns the ID.
func (s *Store) SaveCategory(ctx context.Context, id int64, name string, sameAs int64) (int64, error) {
	name, err := cleanName(name)
	if err != nil {
		return 0, err
	}
	err = s.InTx(ctx, true, func(s *Store) error {
		all, err := s.Categories(ctx)
		if err != nil {
			return err
		}
		if err := mayBe(all, id, name, sameAs); err != nil {
			return err
		}
		if id == 0 {
			res, err := s.q.ExecContext(ctx, `INSERT INTO categories (name, same_as) VALUES (?,?)`, name, link(sameAs))
			if err != nil {
				return err
			}
			id, err = res.LastInsertId()
			return err
		}
		i := slices.IndexFunc(all, func(c Category) bool { return c.ID == id })
		if i < 0 {
			return ErrNotFound
		}
		return s.changeCategory(ctx, all[i], name, sameAs)
	})
	return id, err
}

// mayBe tells why category id cannot have this name, or share the list of sameAs.
func mayBe(all []Category, id int64, name string, sameAs int64) error {
	for _, c := range all {
		if c.ID != id && strings.EqualFold(c.Name, name) {
			return invalid("there is already a category called %s", c.Name)
		}
		if sameAs != 0 && id != 0 && c.SameAs == id {
			return invalid("%s uses the sub-categories of this category, so it needs its own list", c.Name)
		}
	}
	if sameAs == 0 {
		return nil
	}
	i := slices.IndexFunc(all, func(c Category) bool { return c.ID == sameAs })
	if i < 0 || sameAs == id {
		return invalid("choose another category to share sub-categories with")
	}
	if all[i].SameAs != 0 {
		return invalid("%s itself uses the list of another category. Choose that one instead", all[i].Name)
	}
	return nil
}

// changeCategory gives old another name or list, and its discs the name.
func (s *Store) changeCategory(ctx context.Context, old Category, name string, sameAs int64) error {
	if old.SameAs != 0 && sameAs == 0 { // start its own list from the shared one
		if _, err := s.q.ExecContext(ctx, `INSERT OR IGNORE INTO subcategories (category_id, name) SELECT ?, name FROM subcategories WHERE category_id = ?`, old.ID, old.SameAs); err != nil {
			return err
		}
	}
	if sameAs != 0 {
		if _, err := s.q.ExecContext(ctx, `DELETE FROM subcategories WHERE category_id = ?`, old.ID); err != nil {
			return err
		}
	}
	for _, table := range []string{"discs", "loose"} {
		if old.Name == name {
			break
		}
		if _, err := s.q.ExecContext(ctx, `UPDATE `+table+` SET category = ? WHERE category = ? COLLATE NOCASE`, name, old.Name); err != nil {
			return err
		}
	}
	_, err := s.q.ExecContext(ctx, `UPDATE categories SET name = ?, same_as = ? WHERE id = ?`, name, link(sameAs), old.ID)
	return err
}

// DeleteCategory takes a category off the list. Discs keep the name.
func (s *Store) DeleteCategory(ctx context.Context, id int64) error {
	_, all, err := s.category(ctx, id)
	if err != nil {
		return err
	}
	for _, c := range all {
		if c.SameAs == id {
			return invalid("%s uses the sub-categories of this category. Give it its own list first", c.Name)
		}
	}
	return affected(s.q.ExecContext(ctx, `DELETE FROM categories WHERE id = ?`, id))
}

// AddSubcategory adds to the list the category uses, which may be shared.
func (s *Store) AddSubcategory(ctx context.Context, category int64, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	c, _, err := s.category(ctx, category)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(c.Subs, func(x Subcategory) bool { return strings.EqualFold(x.Name, name) }) {
		return invalid("%s already has the sub-category %s", c.Name, name)
	}
	owner := c.ID
	if c.SameAs != 0 {
		owner = c.SameAs
	}
	_, err = s.q.ExecContext(ctx, `INSERT INTO subcategories (category_id, name) VALUES (?,?)`, owner, name)
	return err
}

// RenameSubcategory also changes the discs that have it, in every category
// that uses the list.
func (s *Store) RenameSubcategory(ctx context.Context, id int64, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	return s.InTx(ctx, true, func(s *Store) error {
		all, err := s.Categories(ctx)
		if err != nil {
			return err
		}
		found := false
		for _, c := range all {
			i := slices.IndexFunc(c.Subs, func(x Subcategory) bool { return x.ID == id })
			if i < 0 {
				continue
			}
			found = true
			for _, x := range c.Subs {
				if x.ID != id && strings.EqualFold(x.Name, name) {
					return invalid("%s already has the sub-category %s", c.Name, x.Name)
				}
			}
			for _, table := range []string{"discs", "loose"} {
				if _, err := s.q.ExecContext(ctx, `UPDATE `+table+` SET subcategory = ? WHERE category = ? COLLATE NOCASE AND subcategory = ? COLLATE NOCASE`, name, c.Name, c.Subs[i].Name); err != nil {
					return err
				}
			}
		}
		if !found {
			return ErrNotFound
		}
		_, err = s.q.ExecContext(ctx, `UPDATE subcategories SET name = ? WHERE id = ?`, name, id)
		return err
	})
}

func (s *Store) DeleteSubcategory(ctx context.Context, id int64) error {
	return affected(s.q.ExecContext(ctx, `DELETE FROM subcategories WHERE id = ?`, id))
}

// RestoreCategories brings back the original categories and sub-categories
// that are missing. With reset, everything the user added goes as well. Discs
// are never changed.
func (s *Store) RestoreCategories(ctx context.Context, reset bool) error {
	return s.InTx(ctx, true, func(s *Store) error {
		if reset {
			if _, err := s.q.ExecContext(ctx, `UPDATE categories SET same_as = NULL; DELETE FROM categories`); err != nil {
				return err
			}
		}
		for _, o := range originals {
			if _, err := s.q.ExecContext(ctx, `INSERT OR IGNORE INTO categories (name, same_as)
VALUES (?, (SELECT COALESCE(same_as, id) FROM categories WHERE name = ?))`, o.Name, o.SameAs); err != nil {
				return err
			}
			if err := s.addOriginals(ctx, o); err != nil {
				return err
			}
		}
		return nil
	})
}

// addOriginals adds what is missing to a category that has its own list.
func (s *Store) addOriginals(ctx context.Context, o original) error {
	for _, sub := range o.Subs {
		if _, err := s.q.ExecContext(ctx, `INSERT OR IGNORE INTO subcategories (category_id, name)
SELECT id, ? FROM categories WHERE name = ? AND same_as IS NULL`, sub, o.Name); err != nil {
			return err
		}
	}
	return nil
}

// RestoreCategory puts one category back as it was originally.
func (s *Store) RestoreCategory(ctx context.Context, id int64) error {
	return s.InTx(ctx, true, func(s *Store) error {
		c, _, err := s.category(ctx, id)
		if err != nil {
			return err
		}
		o, ok := originalOf(c.Name)
		if !ok {
			return invalid("%s is your own category, so there is no original to go back to", c.Name)
		}
		var sameAs int64
		if o.SameAs != "" {
			err := s.q.QueryRowContext(ctx, `SELECT id FROM categories WHERE name = ? AND same_as IS NULL`, o.SameAs).Scan(&sameAs)
			if err != nil {
				return invalid("%s shares the list of %s, which is missing or shares a list itself. Restore that one first", o.Name, o.SameAs)
			}
		}
		if _, err := s.SaveCategory(ctx, id, o.Name, sameAs); err != nil {
			return err
		}
		if sameAs != 0 {
			return nil
		}
		if _, err := s.q.ExecContext(ctx, `DELETE FROM subcategories WHERE category_id = ?`, id); err != nil {
			return err
		}
		return s.addOriginals(ctx, o)
	})
}

// plain drops the marker of ErrInvalid from a message.
func plain(err error) error {
	return errors.New(strings.TrimPrefix(err.Error(), ErrInvalid.Error()+": "))
}
