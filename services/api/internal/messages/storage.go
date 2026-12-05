package messages

const (
	UploadSize          = "file must be nonempty and at most %d MiB"
	UploadPDFSignature  = "PDF signature does not match extension"
	UploadDOCXSignature = "DOCX ZIP signature missing"
	UploadDOCXInvalid   = "invalid DOCX archive"
	UploadDOCXEntries   = "DOCX archive has too many entries"
	UploadDOCXExpanded  = "DOCX expanded size exceeds 64 MiB"
	UploadNotDOCX       = "ZIP is not a DOCX document"
	UploadTextEncoding  = "text must be UTF-8 without binary NUL bytes"
	UploadAllowedTypes  = "allowed types: PDF, DOCX, TXT, MD and HTML"
)
