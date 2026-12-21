package hooks

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"

	"github.com/stoewer/go-strcase"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/generated/tagdefinition"
	"github.com/theopenlane/logx"
)

var (
	// ErrTagDefinitionInUse is returned when there is a db level error fetching all org owned tags
	ErrTagsNotFetched = errors.New("an error occurred while fetching all tags")
)

func HookTagDefinition() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.TagDefinitionFunc(func(ctx context.Context, m *generated.TagDefinitionMutation) (generated.Value, error) {
			name, ok := m.Name()
			if !ok {
				return next.Mutate(ctx, m)
			}

			name = strings.TrimSpace(name)

			searchValue := strings.ToLower(name)

			tag, err := m.Client().TagDefinition.Query().
				Where(
					tagdefinition.Or(
						tagdefinition.NameEqualFold(name),
						func(s *sql.Selector) {
							aliasPredicate := sqljson.ValueContains(
								tagdefinition.FieldAliases,
								name,
							)

							if name == searchValue {
								s.Where(aliasPredicate)

								return
							}

							s.Where(
								sql.Or(
									aliasPredicate,
									sqljson.ValueContains(
										tagdefinition.FieldAliases,
										searchValue,
									),
								),
							)
						},
					),
				).
				First(ctx)

			// if not found, create the tag
			if generated.IsNotFound(err) {

				m.SetSlug(strcase.KebabCase(name))
				m.SetName(searchValue)
				if values, hasAliases := m.Aliases(); hasAliases {
					aliases := make([]string, 0, len(values))

					for _, v := range values {
						alias := strings.TrimSpace(v)
						if alias == "" {
							continue
						}

						aliases = append(aliases, strings.ToLower(alias))
					}

					if len(aliases) > 0 {
						m.SetAliases(aliases)
					}
				}

				return next.Mutate(ctx, m)
			}

			if err != nil {
				logx.FromContext(ctx).Warn().Err(err).Msg("error fetching matching tag definitions")
				return nil, fmt.Errorf("%w: %w", ErrTagsNotFetched, err)
			}

			return tag, nil
		})
	}, ent.OpCreate)
}
