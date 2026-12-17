package descriptor

// DescriptorError is a descriptor or configuration defect: permanent and a
// caller-side problem. The CLI classifies it as DESCRIPTOR_INVALID.
type DescriptorError struct{ Message string }

func (e *DescriptorError) Error() string { return e.Message }
