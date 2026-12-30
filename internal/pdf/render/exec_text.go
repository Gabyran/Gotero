package render

func (r *Renderer) execText(content []byte) error {
	return r.execOps(content)
}
