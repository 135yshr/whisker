package verify

import "github.com/135yshr/whisker/pkg/goreader"

// stdUnmarshal is x, err = json.Unmarshal(data, x).
func (t *translator) stdUnmarshal(e *goreader.Std, args []val, res []sort) ([]string, error) {
	return nil, unsup("%s: json.Unmarshal is not modeled yet", e.At)
}
