// Copyright 2026 Dipjyoti Metia.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0

package generator

import "testing"

// The expected values below were produced by oapi-codegen v2.9.0 (default
// ToCamelCase name normalizer) for the same inputs; generated companion code
// only compiles if these identifiers match it exactly.

func TestGoMethodName_MatchesOapiCodegen(t *testing.T) {
	cases := []struct {
		operationID, method, path, want string
	}{
		{"listPets", "GET", "/pets", "ListPetsWithResponse"},
		{"get_pet_by_id", "GET", "/pets/{id}", "GetPetByIdWithResponse"},
		// '/' is not an oapi-codegen word separator: it is dropped without
		// capitalising the next letter.
		{"items/get", "GET", "/items", "ItemsgetWithResponse"},
		// Non-ASCII letters are kept.
		{"getÜbersicht", "GET", "/u", "GetÜbersichtWithResponse"},
		// A leading digit gets oapi-codegen's "N" type-name prefix.
		{"2faVerify", "POST", "/2fa", "N2faVerifyWithResponse"},
		{"list_pets-v2.sort", "GET", "/x", "ListPetsV2SortWithResponse"},
		{"get odd(things)", "GET", "/x", "GetOddThingsWithResponse"},
		{"!!!", "GET", "/x", "EmptyWithResponse"},
		// Missing operationId: "<lower method>-<path segments>".
		{"", "GET", "/things/{thing-id}", "GetThingsThingIdWithResponse"},
		{"", "DELETE", "/pets/{id}", "DeletePetsIdWithResponse"},
		{"", "GET", "/2fa/codes", "Get2faCodesWithResponse"},
	}
	for _, c := range cases {
		if got := goMethodName(c.operationID, c.method, c.path); got != c.want {
			t.Errorf("goMethodName(%q, %q, %q) = %q; want %q", c.operationID, c.method, c.path, got, c.want)
		}
	}
}

func TestOapiTypeNames_MatchOapiCodegen(t *testing.T) {
	components := map[string]string{
		"Pet":       "Pet",
		"pet_kind":  "PetKind",
		"_status":   "UnderscoreStatus",
		"2Fast":     "N2Fast",
		"$":         "DollarSign",
		"-foo":      "MinusFoo",
		"Übersicht": "Übersicht",
		"a~1b":      "A1b", // raw $ref segment for "a/b"
	}
	for in, want := range components {
		if got := componentTypeName(in); got != want {
			t.Errorf("componentTypeName(%q) = %q; want %q", in, got, want)
		}
	}

	enums := []struct{ opBase, param, want string }{
		{"ListPetsV2Sort", "len", "ListPetsV2SortParamsLen"},
		{"GetOddThings", "sort.order", "GetOddThingsParamsSortOrder"},
		{"GetThingsThingId", "thing-id", "GetThingsThingIdParamsThingId"},
		{"GetÜbersicht", "art", "GetÜbersichtParamsArt"},
		{"Itemsget", "a/b", "ItemsgetParamsAb"},
	}
	for _, c := range enums {
		if got := oapiParamEnumTypeName(c.opBase, c.param); got != c.want {
			t.Errorf("oapiParamEnumTypeName(%q, %q) = %q; want %q", c.opBase, c.param, got, c.want)
		}
	}

	tags := map[string]string{
		"application/json":               "JSON",
		"application/vnd.api+json":       "ApplicationVndAPIPlusJSON",
		"application/merge-patch+json":   "ApplicationMergePatchPlusJSON",
		"application/problem+json":       "ApplicationProblemPlusJSON",
		"application/vnd.uuid.v1+json":   "ApplicationVndUUIDV1PlusJSON",
		"application/json-patch+json":    "ApplicationJSONPatchPlusJSON",
		"application/vnd.github.v3+json": "ApplicationVndGithubV3PlusJSON",
	}
	for in, want := range tags {
		if got := jsonBodyTag(in); got != want {
			t.Errorf("jsonBodyTag(%q) = %q; want %q", in, got, want)
		}
	}
}
