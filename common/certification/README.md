# FedRAMP certification schemas

FedRAMP publishes a JSON schema for each machine-readable document in a certification package. A trust center publishes one of them, the Certification Package Overview. This directory holds the schema that document must match.

## What is here

| File | Contents |
|---|---|
| `schemas/fedramp-certification-package-overview-schema-2026-06-24.json` | The Certification Package Overview schema |
| `schemas/fedramp-common-definitions-schema-2026-06-24.json` | The shared definitions the overview schema references |

Both files are unmodified copies from [FedRAMP/schemas](https://github.com/FedRAMP/schemas). FedRAMP also serves them at <https://www.fedramp.gov/schemas/>.

## How a trust center stores the data

We do not store the overview as one document. Each piece of information lives on the trust center record it describes, so you can edit and publish it like any other trust center setting.

| Information | Where it is stored |
|---|---|
| Company name, website and logo | Existing `TrustCenterSetting` fields |
| Contacts | `TrustCenterSetting.contacts` |
| Product website, secure configuration guidance and programmatic access links | `TrustCenterSetting.product_url`, `secure_configuration_url` and `programmatic_access_url` |
| Service name, description, identifiers, assessor and advisor | `TrustCenterSetting.service_overview` |
| Service model, deployment model and business category | `TrustCenterSetting.service_model`, `deployment_model` and `business_category` |
| Certification type, path and class | `TrustCenterSetting.certification_type`, `certification_path` and `certification_class` |
| Services covered by the certification | `TrustCenterSetting.services` |

The Go types for the JSON fields are in [`common/models/trustcenter_service.go`](../models/trustcenter_service.go). The enumerated values are in `common/enums`, one file for each `TrustCenter*` enum.

The trust center builds the overview document from these fields when it publishes, and checks the result against the schema. A trust center that does not fill in the fields the schema requires publishes no overview.

FedRAMP describes its schemas as a minimal specification, and a document may carry fields a schema does not define. The published overview adds a `metadata.lastUpdated` value, and a security category and scope flag on each service.

## Enumerated values

The schema lists the accepted values for service type, deployment model, business category, and certification type, path and class. Our enums hold the same values in upper case with underscores, such as `PUBLIC_CLOUD` for `Public Cloud` and `TWENTY_X` for `20x`. The trust center converts them back to the FedRAMP spelling when it builds the document.

## Update to a new schema release

FedRAMP releases schemas as dated files and puts the date in the file name.

1. Replace the files in `schemas/` with the new copies and keep the FedRAMP file names.
2. Compare the old overview schema with the new one.
3. Apply each new or changed enumerated value to the matching enum in `common/enums`.
4. Apply each new or changed field to the trust center setting fields and to the trust center code that builds the document.
5. Update the file names in the table above.
