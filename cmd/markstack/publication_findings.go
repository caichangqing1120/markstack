package main

import (
	"context"

	"markstack/internal/publication"
)

type diagramMeasurement = publication.DiagramMeasurement

const minimumDiagramPt = publication.MinimumDiagramPt

func (out *publicationResult) glyphFindings(ctx context.Context, source string, primary, serif []byte, extraBold ...[]byte) {
	f := publication.ProofFindings{Issues: out.issues, Proof: out.proof, Starts: out.starts}
	f.GlyphFindings(ctx, source, primary, serif, extraBold...)
	out.issues = f.Issues
}

func (out *publicationResult) diagramFindings(source string) {
	f := publication.ProofFindings{Issues: out.issues, Proof: out.proof, Starts: out.starts, Diagrams: out.diagrams, OmittedPageIssues: out.omittedPageIssues}
	f.DiagramFindings(source)
	out.issues, out.diagrams, out.omittedPageIssues = f.Issues, f.Diagrams, f.OmittedPageIssues
}
