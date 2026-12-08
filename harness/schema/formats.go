package schema

// Formats are every format JSON Schema 2020-12 defines, by name, plus url
// and json-pointer-uri-fragment, which TypeBox and ajv-formats also check.
// Pass them as CompileOptions.Formats; without them format is an
// annotation.
var Formats = map[string]FormatCheck{
	"date":                      isDate,
	"date-time":                 isDateTime,
	"duration":                  isDuration,
	"email":                     isEmail,
	"hostname":                  isHostname,
	"idn-email":                 isIdnEmail,
	"idn-hostname":              isIdnHostname,
	"ipv4":                      isIPv4,
	"ipv6":                      isIPv6,
	"iri":                       isIri,
	"iri-reference":             isIriReference,
	"json-pointer":              isJsonPointer,
	"json-pointer-uri-fragment": isJsonPointerUriFragment,
	"regex":                     isRegex,
	"relative-json-pointer":     isRelativeJsonPointer,
	"time":                      isTime,
	"uri":                       isUri,
	"uri-reference":             isUriReference,
	"uri-template":              isUriTemplate,
	"url":                       isUrl,
	"uuid":                      isUuid,
}
