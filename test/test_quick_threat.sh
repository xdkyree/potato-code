#!/bin/bash
echo "Quick threat classification test with top 3 models"
echo "=================================================="
echo

for model in "qwen2.5:1.5b" "llama3.2:3b" "phi3.5:latest"; do
    echo "Testing: $model"
    export OLLAMA_MODEL=$model
    go run test_prompt_comparison.go 2>&1 | grep -E "(Testing Model|Got:|Results:|Improvement|Regression)"
    echo
done
