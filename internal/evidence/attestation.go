package evidence

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/result"
)

const (
	// BundleIdentitySchemaVersion is the expected schema_version in bundle-manifest.json.
	BundleIdentitySchemaVersion = "bundle-identity/v1"
	// MetadataKeyModelBundleID is the candidate.metadata key storing the model bundle digest.
	MetadataKeyModelBundleID = "model_bundle_id"

	// InTotoPayloadType is the standard DSSE payload media type for in-toto statements.
	InTotoPayloadType = "application/vnd.in-toto+json"
	// InTotoStatementV1Type is the standard in-toto Statement v1 URI.
	InTotoStatementV1Type = "https://in-toto.io/Statement/v1"
	// EvaluationEvidencePredicateType is the in-toto v1 predicate URI for signed evaluation evidence.
	EvaluationEvidencePredicateType = "https://github.com/devenes/ai-model-provenance-gate/attestation/evaluation-evidence/v1"

	// BindingModeNativeEvaluator indicates the report natively contains candidate.metadata.model_bundle_id and is attested at evaluation time.
	BindingModeNativeEvaluator = "NATIVE_CI_EVALUATOR"
	// AttestationKindTrustedEvaluator indicates the evaluation attestation was emitted by an automated trusted evaluator at evaluation time.
	AttestationKindTrustedEvaluator = "TRUSTED_EVALUATOR_ATTESTATION"
)

var (
	sha256DigestRegex = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

	// ErrInvalidBundleManifest is returned when a bundle-manifest.json file is malformed or tampered.
	ErrInvalidBundleManifest = errors.New("invalid or tampered bundle-manifest.json")
	// ErrBundleIDConflict is returned when candidate.yaml declares a model_bundle_id that conflicts with --bundle-manifest.
	ErrBundleIDConflict = errors.New("candidate.metadata.model_bundle_id conflicts with bundle-manifest.json")
	// ErrInvalidSigningKey is returned when the evaluator PEM private key cannot be parsed.
	ErrInvalidSigningKey = errors.New("invalid evaluator PEM private key")
)

// BundleManifestFileEntry represents a file entry inside bundle-manifest.json.
type BundleManifestFileEntry struct {
	Path               string `json:"path"`
	Size               int64  `json:"size"`
	SHA256             string `json:"sha256"`
	Role               string `json:"role"`
	MetadataProvenance string `json:"metadata_provenance,omitempty"`
}

// canonicalFileEntry matches bundle-identity/v1 RFC 8785 JCS input.
type canonicalFileEntry struct {
	Path   string `json:"path"`
	Role   string `json:"role"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// canonicalBundleIdentityDoc matches bundle-identity/v1 RFC 8785 JCS document.
type canonicalBundleIdentityDoc struct {
	Files         []canonicalFileEntry `json:"files"`
	SchemaVersion string               `json:"schema_version"`
}

// BundleManifestInfo holds the verified identity extracted from bundle-manifest.json.
type BundleManifestInfo struct {
	SchemaVersion  string                    `json:"schema_version"`
	BundleID       string                    `json:"bundle_id"`
	ManifestDigest string                    `json:"manifest_digest"`
	FileCount      int                       `json:"file_count"`
	TotalBytes     int64                     `json:"total_bytes"`
	Files          []BundleManifestFileEntry `json:"files"`
}

// DSSESignature represents a signature entry inside a DSSE v1.0 envelope.
type DSSESignature struct {
	KeyID string `json:"keyid"`
	Sig   string `json:"sig"`
}

// DSSEEnvelope represents a Dead Simple Signing Envelope (DSSE v1.0).
type DSSEEnvelope struct {
	PayloadType string          `json:"payloadType"`
	Payload     string          `json:"payload"`
	Signatures  []DSSESignature `json:"signatures"`
}

// InTotoResourceDescriptor represents an in-toto v1 subject entry.
type InTotoResourceDescriptor struct {
	Name   string            `json:"name"`
	Digest map[string]string `json:"digest"`
}

// InTotoStatement represents an in-toto Attestation Statement v1.
type InTotoStatement struct {
	Type          string                     `json:"_type"`
	Subject       []InTotoResourceDescriptor `json:"subject"`
	PredicateType string                     `json:"predicateType"`
	Predicate     json.RawMessage            `json:"predicate"`
}

// EvaluationEvidencePredicate matches the evaluation-evidence/v1 predicate contract in ai-model-provenance-gate.
type EvaluationEvidencePredicate struct {
	SchemaVersion       string `json:"schema_version"`
	AttestationKind     string `json:"attestation_kind,omitempty"`
	Timestamp           string `json:"timestamp"`
	ModelBundleID       string `json:"model_bundle_id"`
	BindingMode         string `json:"binding_mode,omitempty"`
	ReportDigest        string `json:"report_digest"`
	RunID               string `json:"run_id"`
	EvaluationTimestamp string `json:"evaluation_timestamp,omitempty"`
	ToolVersion         string `json:"tool_version,omitempty"`
	GateStatus          string `json:"gate_status"`
	EvidenceQuality     string `json:"evidence_quality"`
	SuiteDigest         string `json:"suite_digest"`
	DatasetDigest       string `json:"dataset_digest"`
	EvaluatorName       string `json:"evaluator_name,omitempty"`
	EvaluatorVersion    string `json:"evaluator_version,omitempty"`
	ExecutionMode       string `json:"execution_mode,omitempty"`
	CandidateName       string `json:"candidate_name"`
	CandidateDigest     string `json:"candidate_digest,omitempty"`
	PromptConfigDigest  string `json:"prompt_config_digest,omitempty"`
}

// ValidateSHA256Digest checks that s matches "sha256:<64-lowercase-hex>".
func ValidateSHA256Digest(s string) error {
	if !sha256DigestRegex.MatchString(s) {
		return fmt.Errorf("invalid sha256 digest %q (expected sha256:<64-lowercase-hex>)", s)
	}
	return nil
}

// LoadAndVerifyBundleManifest reads, parses, and cryptographically verifies a bundle-manifest.json file.
// It recomputes both the RFC 8785 JCS bundle_id from files[] and the RFC 8785 JCS manifest_digest.
func LoadAndVerifyBundleManifest(path string) (*BundleManifestInfo, error) {
	cleanPath := strings.TrimSpace(path)
	if cleanPath == "" {
		return nil, fmt.Errorf("%w: empty bundle manifest path", ErrInvalidBundleManifest)
	}
	raw, err := os.ReadFile(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("read bundle manifest %q: %w", cleanPath, err)
	}
	return ParseAndVerifyBundleManifestBytes(raw)
}

// ParseAndVerifyBundleManifestBytes parses and cryptographically verifies bundle-manifest.json bytes in memory.
func ParseAndVerifyBundleManifestBytes(raw []byte) (*BundleManifestInfo, error) {
	var info BundleManifestInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return nil, fmt.Errorf("%w: decode JSON: %v", ErrInvalidBundleManifest, err)
	}
	if info.SchemaVersion != BundleIdentitySchemaVersion {
		return nil, fmt.Errorf("%w: schema_version %q != %q", ErrInvalidBundleManifest, info.SchemaVersion, BundleIdentitySchemaVersion)
	}
	if err := ValidateSHA256Digest(info.BundleID); err != nil {
		return nil, fmt.Errorf("%w: invalid bundle_id: %v", ErrInvalidBundleManifest, err)
	}
	if err := ValidateSHA256Digest(info.ManifestDigest); err != nil {
		return nil, fmt.Errorf("%w: invalid manifest_digest: %v", ErrInvalidBundleManifest, err)
	}
	if len(info.Files) == 0 || info.FileCount != len(info.Files) {
		return nil, fmt.Errorf("%w: file_count %d does not match files length %d", ErrInvalidBundleManifest, info.FileCount, len(info.Files))
	}

	// 1. Recompute bundle-identity/v1 from files[].
	cFiles := make([]canonicalFileEntry, len(info.Files))
	var totalBytes int64
	for i, f := range info.Files {
		if strings.TrimSpace(f.Path) == "" || strings.TrimSpace(f.Role) == "" {
			return nil, fmt.Errorf("%w: file entry %d missing path or role", ErrInvalidBundleManifest, i)
		}
		if err := ValidateSHA256Digest(f.SHA256); err != nil {
			return nil, fmt.Errorf("%w: file %q invalid sha256: %v", ErrInvalidBundleManifest, f.Path, err)
		}
		cFiles[i] = canonicalFileEntry{
			Path:   f.Path,
			Role:   f.Role,
			SHA256: f.SHA256,
			Size:   f.Size,
		}
		totalBytes += f.Size
	}
	if totalBytes != info.TotalBytes {
		return nil, fmt.Errorf("%w: total_bytes %d != sum of file sizes %d", ErrInvalidBundleManifest, info.TotalBytes, totalBytes)
	}
	sort.Slice(cFiles, func(i, j int) bool {
		return cFiles[i].Path < cFiles[j].Path
	})
	doc := canonicalBundleIdentityDoc{
		Files:         cFiles,
		SchemaVersion: BundleIdentitySchemaVersion,
	}
	docBytes, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("%w: marshal canonical doc: %v", ErrInvalidBundleManifest, err)
	}
	jcsDoc, err := CanonicalizeJSON(docBytes)
	if err != nil {
		return nil, fmt.Errorf("%w: canonicalize bundle identity: %v", ErrInvalidBundleManifest, err)
	}
	recomputedBundleID := computeBytesSHA256(jcsDoc)
	if recomputedBundleID != info.BundleID {
		return nil, fmt.Errorf("%w: recomputed bundle_id %s != declared bundle_id %s", ErrInvalidBundleManifest, recomputedBundleID, info.BundleID)
	}

	// 2. Recompute manifest_digest by setting "manifest_digest": "" on the parsed JSON map and applying RFC 8785 JCS.
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var rawMap map[string]any
	if err := dec.Decode(&rawMap); err != nil {
		return nil, fmt.Errorf("%w: decode manifest map: %v", ErrInvalidBundleManifest, err)
	}
	rawMap["manifest_digest"] = ""
	var buf bytes.Buffer
	if err := writeCanonicalValue(&buf, rawMap); err != nil {
		return nil, fmt.Errorf("%w: canonicalize manifest map: %v", ErrInvalidBundleManifest, err)
	}
	recomputedManifestDigest := computeBytesSHA256(buf.Bytes())
	if recomputedManifestDigest != info.ManifestDigest {
		return nil, fmt.Errorf("%w: recomputed manifest_digest %s != declared manifest_digest %s", ErrInvalidBundleManifest, recomputedManifestDigest, info.ManifestDigest)
	}

	return &info, nil
}

// BindCandidateToBundleID validates or populates candidate.metadata.model_bundle_id.
func BindCandidateToBundleID(cand *config.CandidateConfig, bundleID string) error {
	if err := ValidateSHA256Digest(bundleID); err != nil {
		return err
	}
	if cand.Metadata.Metadata == nil {
		cand.Metadata.Metadata = make(map[string]string)
	}
	existing := strings.TrimSpace(cand.Metadata.Metadata[MetadataKeyModelBundleID])
	if existing != "" && existing != bundleID {
		return fmt.Errorf("%w: candidate.metadata[%q]=%s != bundle manifest bundle_id=%s", ErrBundleIDConflict, MetadataKeyModelBundleID, existing, bundleID)
	}
	cand.Metadata.Metadata[MetadataKeyModelBundleID] = bundleID
	return nil
}

// ResolveAttestationOutputPath determines the output file path for a signed evaluation DSSE attestation.
func ResolveAttestationOutputPath(outputPath string, explicitAttestationPath string) string {
	if strings.TrimSpace(explicitAttestationPath) != "" {
		return strings.TrimSpace(explicitAttestationPath)
	}
	clean := strings.TrimSpace(outputPath)
	if strings.HasSuffix(strings.ToLower(clean), ".json") {
		return clean[:len(clean)-len(".json")] + ".dsse.json"
	}
	return filepath.Join(clean, "evaluation.dsse.json")
}

// ValidateSigningKeyPEM validates that rawPEM contains a supported private signing key before evaluation begins.
func ValidateSigningKeyPEM(rawPEM []byte, keyID string) error {
	_, _, _, err := parsePrivateKeyPEM(rawPEM, keyID)
	return err
}

// SignNativeEvaluationAttestation creates a signed DSSE v1.0 evaluation-evidence/v1 attestation at evaluation time.
func SignNativeEvaluationAttestation(
	reportJSONBytes []byte,
	rep *result.Report,
	modelBundleID string,
	privKeyPEM []byte,
	keyID string,
	timestamp string,
) (dsseBytes []byte, signerFingerprint string, err error) {
	if err := ValidateSHA256Digest(modelBundleID); err != nil {
		return nil, "", fmt.Errorf("invalid model_bundle_id: %w", err)
	}
	signer, resolvedKeyID, fp, err := parsePrivateKeyPEM(privKeyPEM, keyID)
	if err != nil {
		return nil, "", err
	}

	if rep.Candidate.Metadata != nil {
		declared := strings.TrimSpace(rep.Candidate.Metadata[MetadataKeyModelBundleID])
		if declared != "" && declared != modelBundleID {
			return nil, "", fmt.Errorf("%w: report candidate.metadata[%q]=%s != %s", ErrBundleIDConflict, MetadataKeyModelBundleID, declared, modelBundleID)
		}
	}

	reportDigest := config.ComputeNormalizedSHA256(reportJSONBytes)
	bundleHex := strings.TrimPrefix(modelBundleID, "sha256:")
	if strings.TrimSpace(timestamp) == "" {
		timestamp = time.Now().UTC().Format(time.RFC3339)
	}

	pred := EvaluationEvidencePredicate{
		SchemaVersion:       "evaluation-evidence/v1",
		AttestationKind:     AttestationKindTrustedEvaluator,
		Timestamp:           timestamp,
		ModelBundleID:       modelBundleID,
		BindingMode:         BindingModeNativeEvaluator,
		ReportDigest:        reportDigest,
		RunID:               rep.RunID,
		EvaluationTimestamp: rep.Timestamp,
		ToolVersion:         rep.ToolVersion,
		GateStatus:          string(rep.GateStatus),
		EvidenceQuality:     string(rep.EvidenceQuality),
		SuiteDigest:         rep.Suite.Digest,
		DatasetDigest:       rep.Dataset.Digest,
		EvaluatorName:       rep.Evaluator.Name,
		EvaluatorVersion:    rep.Evaluator.Version,
		ExecutionMode:       rep.Execution.Mode,
		CandidateName:       rep.Candidate.Name,
		CandidateDigest:     rep.Candidate.Digest,
		PromptConfigDigest:  rep.Candidate.Digest,
	}
	predBytes, err := json.Marshal(pred)
	if err != nil {
		return nil, "", fmt.Errorf("marshal evaluation predicate: %w", err)
	}

	stmt := InTotoStatement{
		Type: InTotoStatementV1Type,
		Subject: []InTotoResourceDescriptor{
			{
				Name: "model-bundle:" + rep.Candidate.Name,
				Digest: map[string]string{
					"sha256": bundleHex,
				},
			},
		},
		PredicateType: EvaluationEvidencePredicateType,
		Predicate:     predBytes,
	}
	stmtBytes, err := json.Marshal(stmt)
	if err != nil {
		return nil, "", fmt.Errorf("marshal in-toto statement: %w", err)
	}

	pae := dssePAE(InTotoPayloadType, stmtBytes)
	sigBytes, err := signPAE(pae, signer)
	if err != nil {
		return nil, "", err
	}

	env := DSSEEnvelope{
		PayloadType: InTotoPayloadType,
		Payload:     base64.StdEncoding.EncodeToString(stmtBytes),
		Signatures: []DSSESignature{
			{
				KeyID: resolvedKeyID,
				Sig:   base64.StdEncoding.EncodeToString(sigBytes),
			},
		},
	}
	pretty, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return nil, "", fmt.Errorf("marshal DSSE envelope: %w", err)
	}
	pretty = append(pretty, '\n')
	return pretty, fp, nil
}

func computeBytesSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func dssePAE(payloadType string, rawPayload []byte) []byte {
	header := fmt.Sprintf("DSSEv1 %d %s %d ", len(payloadType), payloadType, len(rawPayload))
	out := make([]byte, len(header)+len(rawPayload))
	copy(out, header)
	copy(out[len(header):], rawPayload)
	return out
}

func parsePrivateKeyPEM(rawPEM []byte, keyID string) (crypto.Signer, string, string, error) {
	block, _ := pem.Decode(rawPEM)
	if block == nil {
		return nil, "", "", fmt.Errorf("%w: no PEM block found", ErrInvalidSigningKey)
	}
	var parsed any
	var err error
	switch block.Type {
	case "PRIVATE KEY":
		parsed, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		parsed, err = x509.ParseECPrivateKey(block.Bytes)
	case "RSA PRIVATE KEY":
		parsed, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	default:
		return nil, "", "", fmt.Errorf("%w: unsupported PEM block type %q", ErrInvalidSigningKey, block.Type)
	}
	if err != nil {
		return nil, "", "", fmt.Errorf("%w: %v", ErrInvalidSigningKey, err)
	}
	signer, ok := parsed.(crypto.Signer)
	if !ok {
		return nil, "", "", fmt.Errorf("%w: key type %T does not implement crypto.Signer", ErrInvalidSigningKey, parsed)
	}
	der, err := x509.MarshalPKIXPublicKey(signer.Public())
	if err != nil {
		return nil, "", "", fmt.Errorf("%w: marshal PKIX public key: %v", ErrInvalidSigningKey, err)
	}
	fp := computeBytesSHA256(der)
	resolvedKeyID := strings.TrimSpace(keyID)
	if resolvedKeyID == "" {
		resolvedKeyID = strings.TrimPrefix(fp, "sha256:")[:16]
	}
	return signer, resolvedKeyID, fp, nil
}

func signPAE(pae []byte, signer crypto.Signer) ([]byte, error) {
	switch k := signer.Public().(type) {
	case ed25519.PublicKey:
		return signer.Sign(rand.Reader, pae, crypto.Hash(0))
	case *ecdsa.PublicKey:
		switch k.Curve {
		case elliptic.P256():
			h := sha256.Sum256(pae)
			return signer.Sign(rand.Reader, h[:], crypto.SHA256)
		case elliptic.P384():
			h := sha512.Sum384(pae)
			return signer.Sign(rand.Reader, h[:], crypto.SHA384)
		case elliptic.P521():
			h := sha512.Sum512(pae)
			return signer.Sign(rand.Reader, h[:], crypto.SHA512)
		default:
			return nil, fmt.Errorf("%w: unsupported ECDSA curve", ErrInvalidSigningKey)
		}
	case *rsa.PublicKey:
		h := sha256.Sum256(pae)
		return signer.Sign(rand.Reader, h[:], crypto.SHA256)
	default:
		return nil, fmt.Errorf("%w: unsupported key type %T", ErrInvalidSigningKey, k)
	}
}

// CanonicalizeJSON transforms arbitrary UTF-8 JSON bytes into RFC 8785 (JCS) canonical bytes.
func CanonicalizeJSON(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var val any
	if err := dec.Decode(&val); err != nil {
		return nil, fmt.Errorf("decode JSON for canonicalization: %w", err)
	}
	var buf bytes.Buffer
	if err := writeCanonicalValue(&buf, val); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeCanonicalValue(buf *bytes.Buffer, v any) error {
	switch val := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if val {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case string:
		writeCanonicalString(buf, val)
	case json.Number:
		s := val.String()
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			buf.WriteString(strconv.FormatInt(i, 10))
			return nil
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return fmt.Errorf("invalid JSON number %q: %w", s, err)
		}
		if f == 0 {
			buf.WriteString("0")
			return nil
		}
		buf.WriteString(strconv.FormatFloat(f, 'g', -1, 64))
	case []any:
		buf.WriteByte('[')
		for i, elem := range val {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonicalValue(buf, elem); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			return compareUTF16(keys[i], keys[j]) < 0
		})
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeCanonicalString(buf, k)
			buf.WriteByte(':')
			if err := writeCanonicalValue(buf, val[k]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		return fmt.Errorf("unsupported JSON value type %T", v)
	}
	return nil
}

func writeCanonicalString(buf *bytes.Buffer, s string) {
	buf.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if r < 0x20 {
				_, _ = fmt.Fprintf(buf, `\u%04x`, r)
			} else {
				buf.WriteRune(r)
			}
		}
	}
	buf.WriteByte('"')
}

func compareUTF16(a, b string) int {
	ua := utf16.Encode([]rune(a))
	ub := utf16.Encode([]rune(b))
	minLen := len(ua)
	if len(ub) < minLen {
		minLen = len(ub)
	}
	for i := 0; i < minLen; i++ {
		if ua[i] < ub[i] {
			return -1
		}
		if ua[i] > ub[i] {
			return 1
		}
	}
	if len(ua) < len(ub) {
		return -1
	}
	if len(ua) > len(ub) {
		return 1
	}
	return 0
}
