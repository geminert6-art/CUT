package streammedia

import (
	"context"
	"github.com/geminert6-art/cut/timeline2"
)

// The original spool adapter remains the default for existing callers.
// Explicit streaming uses the separately admitted wide CPU reference path.
func AdmitConfiguredComposite(d timeline2.Document, o DirectOptions) (CompositeAdmission, error) {
	if o.StreamComposite {
		if o.StyledCaptions != nil {
			p, e := AdmitCompositeStreamStyledCandidate(d, o)
			return p.CompositeAdmission, e
		}
		p, e := AdmitCompositeStreamWideCandidate(d, o)
		return p.CompositeAdmission, e
	}
	return AdmitCompositeVideo(d, o)
}
func RenderConfiguredComposite(ctx context.Context, t DirectTools, d timeline2.Document, records map[string]DirectAsset, o DirectOptions) (*DirectResult, error) {
	if o.StreamComposite {
		var r *DirectResult
		var evidence CompositeStreamEvidence
		var e error
		if o.StyledCaptions != nil {
			r, evidence, e = RenderCompositeStreamStyledCandidate(ctx, t, d, records, o)
		} else {
			r, evidence, e = RenderCompositeStreamWideCandidate(ctx, t, d, records, o)
		}
		if e == nil && r != nil {
			r.Stream = &evidence
		}
		return r, e
	}
	return RenderCompositeVideo(ctx, t, d, records, o)
}
