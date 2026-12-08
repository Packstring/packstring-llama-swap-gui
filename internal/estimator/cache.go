package estimator

import (
	"fmt"
	"os"
	"sync"
)

// The lanes view refreshes every two seconds and estimates every model card.
// Parsing a large GGUF header takes about 30 ms, so remember results until the
// request or the file changes.
var estimateCache struct {
	sync.Mutex
	m map[string]Result
}

// EstimateCached is Estimate with a small in-memory cache keyed on the request
// and the model file's size and modification time.
func EstimateCached(r Request) (Result, error) {
	st, err := os.Stat(r.Model)
	if err != nil {
		return Estimate(r)
	}
	key := fmt.Sprintf("%#v|%d|%d", r, st.Size(), st.ModTime().UnixNano())
	estimateCache.Lock()
	if res, ok := estimateCache.m[key]; ok {
		estimateCache.Unlock()
		return res, nil
	}
	estimateCache.Unlock()
	res, err := Estimate(r)
	if err != nil {
		return res, err
	}
	estimateCache.Lock()
	if estimateCache.m == nil || len(estimateCache.m) > 256 {
		estimateCache.m = map[string]Result{}
	}
	estimateCache.m[key] = res
	estimateCache.Unlock()
	return res, nil
}
