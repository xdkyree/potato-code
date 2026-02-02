#!/bin/bash

# Phase 3 Test Runner - Data Storage & Schema Testing
# Tests result flattening, price extraction, offer type classification, and segment linkage

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR/.."

echo "==================================="
echo "Phase 3: Data Storage & Schema Tests"
echo "==================================="
echo ""

# Check dependencies
echo "Checking dependencies..."
if ! go list -m github.com/google/uuid >/dev/null 2>&1; then
    echo "Installing github.com/google/uuid..."
    go get github.com/google/uuid
fi

if ! go list -m github.com/stretchr/testify >/dev/null 2>&1; then
    echo "Installing github.com/stretchr/testify..."
    go get github.com/stretchr/testify/assert
    go get github.com/stretchr/testify/require
fi

echo "✓ Dependencies ready"
echo ""

# Run all Phase 3 tests
echo "Running Phase 3 tests..."
echo ""

go test -v ./test/test_phase3.go 2>&1 | tee /tmp/phase3_test_output.txt

echo ""
echo "==================================="
echo "Phase 3 Test Summary"
echo "==================================="

# Count test results
TOTAL=$(grep -c "=== RUN" /tmp/phase3_test_output.txt || echo "0")
PASSED=$(grep -c "--- PASS:" /tmp/phase3_test_output.txt || echo "0")
FAILED=$(grep -c "--- FAIL:" /tmp/phase3_test_output.txt || echo "0")

echo "Total Tests: $TOTAL"
echo "Passed: $PASSED"
echo "Failed: $FAILED"
echo ""

if [ "$FAILED" -eq 0 ]; then
    echo "✅ All Phase 3 tests passed!"
    echo ""
    echo "Phase 3 Features Validated:"
    echo "  ✓ Result flattening (LLM findings → DB rows)"
    echo "  ✓ Price extraction (various formats)"
    echo "  ✓ Offer type classification (19 types)"
    echo "  ✓ Target layer determination (L4/L7/Mixed)"
    echo "  ✓ Segment ID linkage (traceability)"
    echo "  ✓ JSON serialization"
    echo "  ✓ Edge case handling (empty, nil)"
    exit 0
else
    echo "❌ Some tests failed. Check output above."
    exit 1
fi
