package main

import "fmt"

func promptProblem(code int) error {
	var next string
	switch code {
	case 403:
		next = "check workspace business access for this device and Agent with capabilities"
	case 409:
		next = "read the current version and check step IDs and the original request_id before editing"
	case 422:
		next = "this prompt is in use, check combo references before removing it"
	default:
		return nil
	}
	return fmt.Errorf("%w: %s", coreHTTPError(code), next)
}
