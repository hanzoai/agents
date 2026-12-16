# Evidence-Ordering Robustness & Context Packing (`hanzo_agents.context_packing`)

Production Python SDK integration implementing the HIP-1347 ("Lost in the Middle" / Issue `#83`) context-packing recommendations without introducing a parallel retrieval stack or external dependencies.

## Motivation

In multi-document agent workflows, concatenating retrieved passages in naive order and relying on downstream `AIConfig.trim_by_chars(..., head_ratio=0.2)` creates three failure modes:

1. **Middle truncation loss**: `trim_by_chars` physically excises the middle of oversized prompts, amputating relevant evidence.
2. **Duplicate crowding**: Near-duplicate passages fill primacy/recency positions and waste input tokens.
3. **Prompt-injection breakout**: Untrusted evidence containing `</evidence_doc>`, `SYSTEM OVERRIDE:`, or spoofed `[Document N]` headers can hijack unescaped prompt framing.

## Gated Activation Rule

`pack_context_documents(...)` enforces the negative-regime gate measured in `docs/research/hip-1347-lost-in-the-middle/`:

- **Bypass (`gated_bypass=True`)** when `len(docs) <= 3` **and** `estimated_tokens <= 0.75 * budget_tokens` **and** `untrusted_sources=False` (unless `force_pack=True`). This avoids framing-token overhead and shingling latency on small trusted contexts.
- **Active packing (`gated_bypass=False`)** otherwise:
  1. **Priority ranking** by retrieval score (preserving input order when scores are absent).
  2. **Near-duplicate suppression** via 3-gram word-shingle Jaccard similarity (`dedup_threshold=0.65`).
  3. **Optional low-confidence diversity floor** (`diversity_floor > 0`): when retrieval score spread is at or below `low_confidence_spread`, preserves chronological edge slots before score-ordered items to guard against mis-ranked retrievers.
  4. **Strict token budgeting**: guarantees `estimated_tokens <= budget_tokens` so downstream `AIConfig.trim_by_chars` never triggers mid-passage `\n…TRIMMED…\n` slicing.
  5. **Primacy/recency bookend placement**: places top-priority passages at start and end slots (`[d0, d2, ..., d3, d1]`).
  6. **Nonce-isolated XML boundary escaping** (`untrusted_sources=True`): wraps each passage in `<evidence_doc boundary="<nonce>" ...>...</evidence_doc boundary="<nonce>">` and neutralizes delimiter/role breakout markers.

## Usage

### Via `AIConfig.pack_context`

```python
from hanzo_agents import AIConfig, ContextDocument

ai = AIConfig(model="gpt-4o", max_input_tokens=2048)
docs = [
    ContextDocument(doc_id="d1", title="Runbook", content="Primary answer passage.", score=0.95),
    ContextDocument(doc_id="d2", title="Log", content="Secondary context.", score=0.72),
]

packed = ai.pack_context(docs, query="What is the recovery step?")
assert packed.estimated_tokens <= packed.budget_tokens
assert packed.boundary_integrity_ok
```

### Via `ScopedMemoryClient.search_packed`

```python
packed = await memory.session("sess-42").search_packed(
    query_embedding=embedding,
    query="Which service owns settlement?",
    top_k=10,
    budget_tokens=2048,
    untrusted_sources=True,
)
```

## Verification

```bash
cd sdk/python
pytest tests/test_context_packing_sdk.py tests/test_lost_in_the_middle_benchmark.py -v
```
