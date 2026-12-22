package workflowexecution

// ReviewDocument is a view over existing outputs, never another copy of file bodies.
type ReviewDocument struct {
	Usage string `json:"usage,omitempty"`
	DocumentMaterial
	SourceStepID   string `json:"sourceStepId"`
	SourceStepName string `json:"sourceStepName"`
	Version        int    `json:"version"`
	Category       string `json:"category"`
	Confirmed      bool   `json:"confirmed"`
}

func (r *Runtime) ReviewDocuments(instance, step string) ([]ReviewDocument, error) {
	_, current, _, err := r.load(instance, step, false)
	if err != nil {
		return nil, err
	}
	var steps []Step
	if err := r.DB.Where("instance_id=? AND step_order <= ?", instance, current.StepOrder).Order("step_order").Find(&steps).Error; err != nil {
		return nil, err
	}
	nodes, err := ParseGraph(r.Publication.Graph)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	categories := map[string]string{}
	usages := map[string]string{}
	types := map[string]string{}
	for _, n := range nodes {
		names[n.ID] = n.Name
		for _, o := range n.Outputs {
			categories[n.ID+":"+o.ID] = o.Name
			usages[n.ID+":"+o.ID] = outputUsage(o)
			types[n.ID+":"+o.ID] = o.Type
		}
	}
	selected := map[MaterialRef]bool{}
	for _, ref := range current.InputSnapshot.UpstreamMaterials {
		selected[ref] = true
	}
	documents := []ReviewDocument{}
	for _, source := range steps {
		var confirmations []Confirmation
		if err := r.DB.Where("instance_id=? AND step_id=?", instance, source.ID).Find(&confirmations).Error; err != nil {
			return nil, err
		}
		confirmed := map[MaterialRef]bool{}
		for _, c := range confirmations {
			for _, m := range c.MaterialSnapshot {
				confirmed[m.MaterialRef] = true
			}
		}
		var outputs []Output
		if err := r.DB.Where("step_id=? AND input_revision=?", source.ID, source.InputRevision).Order("created_at,id").Find(&outputs).Error; err != nil {
			return nil, err
		}
		for _, out := range outputs {
			if types[source.NodeKey+":"+out.OutputID] == "JSON" && out.SourceRunID != nil {
				for _, m := range structuredReviewMaterials(out, categories[source.NodeKey+":"+out.OutputID], source.InputSnapshot, usages[source.NodeKey+":"+out.OutputID]) {
					m.Selected = selected[m.MaterialRef]
					documents = append(documents, ReviewDocument{DocumentMaterial: m, Usage: usages[source.NodeKey+":"+out.OutputID], SourceStepID: source.ID, SourceStepName: names[source.NodeKey], Category: categories[source.NodeKey+":"+out.OutputID], Version: int(out.DraftVersion), Confirmed: source.Status == "CONFIRMED"})
				}
			}
			if types[source.NodeKey+":"+out.OutputID] == "JSON" {
				continue
			}
			for _, m := range out.Materials {
				version := m.Revision
				if version < 1 {
					version = 1
				}
				m.Selected = selected[m.MaterialRef]
				documents = append(documents, ReviewDocument{Usage: usages[source.NodeKey+":"+out.OutputID], DocumentMaterial: m, SourceStepID: source.ID, SourceStepName: names[source.NodeKey], Version: version, Category: categories[source.NodeKey+":"+out.OutputID], Confirmed: confirmed[m.MaterialRef]})
			}
		}
	}
	materials := make([]*DocumentMaterial, 0, len(documents))
	for i := range documents {
		materials = append(materials, &documents[i].DocumentMaterial)
	}
	if err := r.hydrateDocumentPublications(materials); err != nil {
		return nil, err
	}
	return documents, nil
}

type ReviewSelectionRequest struct {
	ExpectedInputRevision int64         `json:"expectedInputRevision"`
	ExpectedStepVersion   int64         `json:"expectedStepVersion"`
	Materials             []MaterialRef `json:"materials"`
}

func (r *Runtime) SelectReviewDocuments(instance, step string, req ReviewSelectionRequest) (Values, error) {
	i, s, n, err := r.load(instance, step, true)
	if err != nil {
		return nil, err
	}
	if n.Type != "human-check" {
		return nil, fail(422, "NOT_HUMAN_CHECK", "当前步骤不是人工检查")
	}
	if r.CheckWritable != nil {
		if err := r.CheckWritable(); err != nil {
			return nil, err
		}
	}
	if err := writable(i, s, req.ExpectedInputRevision); err != nil {
		return nil, err
	}
	if s.StateVersion != req.ExpectedStepVersion || s.InputSnapshot.InitializedRevision != s.InputRevision {
		return nil, fail(409, "STATE_VERSION_CONFLICT", "步骤已变化，请刷新")
	}
	if len(req.Materials) > 8 {
		return nil, fail(422, "TOO_MANY_MATERIALS", "最多引用 8 份文档")
	}
	documents, err := r.ReviewDocuments(instance, step)
	if err != nil {
		return nil, err
	}
	allowed := map[MaterialRef]DocumentMaterial{}
	for _, doc := range documents {
		allowed[doc.MaterialRef] = doc.DocumentMaterial
	}
	seen := map[MaterialRef]bool{}
	for _, ref := range req.Materials {
		m, ok := allowed[ref]
		if !ok || seen[ref] {
			return nil, fail(422, "INVALID_MATERIAL", "文档引用无效或重复")
		}
		if _, _, err := r.UpstreamDocument(ref, instance); err != nil {
			return nil, err
		}
		if err := r.CheckDocumentGateway(step, m); err != nil {
			return nil, err
		}
		seen[ref] = true
	}
	s.InputSnapshot.UpstreamMaterials = req.Materials
	s.StateVersion++
	if err := r.DB.Save(s).Error; err != nil {
		return nil, err
	}
	return Values{"stepVersion": s.StateVersion}, nil
}
