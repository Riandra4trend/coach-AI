package messages

const (
	StorageUnconfigured     = "Document storage is not configured on this server, so uploads are disabled. Ask your administrator to set it up."
	SearchUnconfigured      = "Semantic search is not configured on this server."
	DocumentStoreFailed     = "The document could not be stored. Try again shortly."
	UploadTooLarge          = "The file is larger than %d MiB."
	WorkerNotRunning        = "The background worker is not running, so this document was not indexed. Ask your administrator to start it, then re-index."
	DocumentNeedsOCR        = "This PDF has no extractable text. Run OCR on the original and upload a searchable PDF."
	DocumentTextTooLarge    = "The document's extracted text is larger than 16 MiB."
	DocumentDOCXMissingBody = "The DOCX file has no main document part."
	DocumentIndexFailed     = "Indexing failed. Re-index the document, and ask your administrator if it keeps failing."
	DocumentKeywordOnly     = "Searchable by keyword only. Semantic search is not configured on this server; re-index once your administrator enables it."
	DocumentVectorsRetrying = "Searchable by keyword now. Adding vectors is retried automatically."
	DocumentQuotaQueued     = "Gemini's daily embedding limit is used up; indexing resumes after %s. The previous version keeps answering."
	DocumentQuotaKeyword    = "Searchable by keyword now. Vectors are added after Gemini's daily embedding limit resets at %s."
	DocumentOriginalMissing = "The stored original of this document could not be read. Upload it again."
)
