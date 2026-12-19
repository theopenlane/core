package model

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"sync"

	openfga "github.com/openfga/go-sdk"
	language "github.com/openfga/language/pkg/go/transformer"
	"github.com/pkg/errors"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/theopenlane/core/common/fgascopes"
	"github.com/theopenlane/core/v2/fga/generate/modelparse"
)

const (
	// relationPartsCount is the expected number of parts when splitting a relation like "can_view_object"
	relationPartsCount = 3
)

//go:embed generated/crud.fga
var embeddedCrudModel []byte

//go:embed roles/roles.fga
var embeddedRolesModel []byte

//go:embed generated/version.fga
var embeddedVersionModel []byte

// versionMarkerPattern matches the generated marker type in the version file
var versionMarkerPattern = regexp.MustCompile(`(?m)^type (model_version_[a-f0-9]+)$`)

// ErrNoVersionMarker is returned when the embedded version file carries no marker type
var ErrNoVersionMarker = errors.New("no fga model version marker found, run task fga:generate:version")

// VersionMarker returns the marker type name stamped into the model shipped with this build,
// which identifies the model in the fga store that matches this build
func VersionMarker() (string, error) {
	match := versionMarkerPattern.FindSubmatch(embeddedVersionModel)
	if match == nil {
		return "", ErrNoVersionMarker
	}

	return string(match[1]), nil
}

var (
	crudOnce  sync.Once
	crudModel *openfga.AuthorizationModel
	crudErr   error

	rolesOnce  sync.Once
	rolesModel *openfga.AuthorizationModel
	rolesErr   error

	organizationRolesOnce     sync.Once
	organizationRoles         []fgascopes.OrganizationRole
	organizationRolesParseErr error
)

func parseAuthorizationModel(embeddedModel []byte) (*openfga.AuthorizationModel, error) {
	protoModel, err := language.TransformDSLToProto(string(embeddedModel))
	if err != nil {
		return nil, errors.Wrap(err, "parse fga model dsl")
	}
	rawJSON, err := protojson.Marshal(protoModel)
	if err != nil {
		return nil, errors.Wrap(err, "marshal fga model")
	}
	var model openfga.AuthorizationModel
	if err := json.Unmarshal(rawJSON, &model); err != nil {
		return nil, errors.Wrap(err, "decode fga model json")
	}
	return &model, nil
}

// GetCrudAuthorizationModel returns the parsed embedded authorization model
func GetCrudAuthorizationModel() (*openfga.AuthorizationModel, error) {
	crudOnce.Do(func() {
		crudModel, crudErr = parseAuthorizationModel(embeddedCrudModel)
	})
	return crudModel, crudErr
}

func GetRolesAuthorizationModel() (*openfga.AuthorizationModel, error) {
	rolesOnce.Do(func() {
		rolesModel, rolesErr = parseAuthorizationModel(embeddedRolesModel)
	})
	return rolesModel, rolesErr
}

// RelationsForService returns relations shaped like can_<verb>_<object> that directly accept service subjects.
func RelationsForService() ([]string, error) {
	model, err := GetCrudAuthorizationModel()
	if err != nil {
		return nil, err
	}

	var relations []string

	for _, td := range model.GetTypeDefinitions() {
		if td.Metadata == nil || td.Metadata.Relations == nil {
			continue
		}

		for rel := range *td.Metadata.Relations {
			parts := strings.SplitN(rel, "_", relationPartsCount)
			if len(parts) != relationPartsCount || parts[0] != "can" {
				continue
			}

			relations = append(relations, rel)
		}
	}

	sort.Strings(relations)

	return relations, nil
}

// OrganizationRoles returns the roles parsed from fga
func OrganizationRoles() ([]fgascopes.OrganizationRole, error) {
	organizationRolesOnce.Do(func() {
		if _, err := GetRolesAuthorizationModel(); err != nil {
			organizationRolesParseErr = err
			return
		}

		roleInfo, err := modelparse.ParseRoleAnnotationsData(embeddedRolesModel)
		if err != nil {
			organizationRolesParseErr = err
			return
		}

		organizationRoles = roleInfo.OrganizationRoles
		sort.Slice(organizationRoles, func(i, j int) bool {
			return organizationRoles[i].ID < organizationRoles[j].ID
		})
	})

	if organizationRolesParseErr != nil {
		return nil, organizationRolesParseErr
	}

	roles := make([]fgascopes.OrganizationRole, len(organizationRoles))
	copy(roles, organizationRoles)
	return roles, nil
}
