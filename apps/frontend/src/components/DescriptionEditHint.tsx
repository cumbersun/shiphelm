import './detailDescription.css';

/** Visual cue only; the description keeps its existing click and save behavior. */
export function DescriptionEditHint() {
    return <span aria-hidden="true" className="detail-description-edit-hint">编辑</span>;
}
