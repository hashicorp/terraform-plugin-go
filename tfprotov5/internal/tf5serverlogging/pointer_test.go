// Copyright IBM Corp. 2020, 2026
// SPDX-License-Identifier: MPL-2.0

package tf5serverlogging_test

//go:fix inline
func pointer[T any](value T) *T {
	return new(value)
}
