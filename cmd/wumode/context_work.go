package main

import (
	"github.com/google/uuid"
	pack "github.com/zxy920319/WuMode-Cli/internal/core/contextpack"
)

// A batch cannot combine responses from different grants, sessions or
// devices. Nothing is written to the output until all reads are checked.
func readWork(req packRequest, project uuid.UUID, route projectAccess, call packCall, mem memoryOpener) (pack.WorkView, error) {
	var zero pack.WorkView
	var identity readerIdentity
	results := make([]pack.Result, 0, len(req.Keys))
	pin := func(who readerIdentity, _ pack.Input, r pack.Result) (pack.Result, error) {
		if len(results) > 0 && who != identity {
			return pack.Result{}, errDenied
		}
		identity = who
		return r, nil
	}
	current := req
	current.Keys = nil
	for _, key := range req.Keys {
		current.Key = key
		r, err := readPackWith(current, project, route, call, pin, mem)
		if err != nil {
			return zero, err
		}
		results = append(results, r)
	}
	return pack.RenderWork(req.Keys, results, req.Budget, pack.WorkReuse{})
}
