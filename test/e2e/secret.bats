#!/usr/bin/env bats

# E2E tests for secret management functionality

# bats file_tags=tier:pr,orkes-only

# Read-after-write rule for these tests:
#
# The server serves `GET /api/secrets/{key}` (`secret get`) from a per-pod in-memory
# cache with a 60s TTL. A PUT or DELETE invalidates the cache only on the pod that
# handled it, so on a multi-pod server a read that lands on another pod can return a
# value that was overwritten or deleted up to 60s earlier. The server does this on
# purpose: it trades cross-pod freshness for read throughput.
#
# The cache never stores a miss, and it is filled only by `secret get`. So a test that
# checks the result of a write must use a key that no `secret get` has read since its
# value last changed. Such a key is not cached on any pod, so the check reads the store.
# This is why the update, stdin and delete tests each use their own key.
SECRET_KEY="e2e_test_secret"
SECRET_KEY_2="e2e_test_secret_2"
SECRET_KEY_UPDATE="e2e_test_secret_update"
SECRET_KEY_STDIN="e2e_test_secret_stdin"
SECRET_KEY_DELETE="e2e_test_secret_delete"
SECRET_VALUE="test_secret_value_12345"
SECRET_VALUE_UPDATED="updated_secret_value_67890"

delete_test_secrets() {
    local key
    for key in "$SECRET_KEY" "$SECRET_KEY_2" "$SECRET_KEY_UPDATE" "$SECRET_KEY_STDIN" "$SECRET_KEY_DELETE"; do
        ./conductor secret delete "$key" -y 2>/dev/null || true
    done
}

setup_file() {
    # Ensure the CLI binary exists
    if [ ! -f "./conductor" ]; then
        echo "ERROR: conductor binary not found. Please build it first."
        exit 1
    fi

    # Clean up any existing test secrets from previous runs
    delete_test_secrets
}

teardown_file() {
    # Clean up test secrets after all tests
    delete_test_secrets
}

# Helper: ensure a secret exists, creating it if needed
ensure_secret() {
    local key="$1"
    local value="$2"
    if ./conductor secret get "$key" >/dev/null 2>&1; then
        return 0
    fi
    ./conductor secret put "$key" "$value"
}

@test "1. Create secret using command arguments" {
    run bash -c "./conductor secret put '$SECRET_KEY' '$SECRET_VALUE' 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "saved successfully"
}

@test "2. Check if secret exists" {
    # Ensure secret exists
    ensure_secret "$SECRET_KEY" "$SECRET_VALUE"

    # Check if it exists
    run bash -c "./conductor secret exists '$SECRET_KEY' 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "exists"
}

@test "3. Get secret value (without --show-value flag)" {
    # Ensure secret exists
    ensure_secret "$SECRET_KEY" "$SECRET_VALUE"

    # Get without showing value
    run bash -c "./conductor secret get '$SECRET_KEY' 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "Secret exists"
    # Should NOT contain the actual value
    ! echo "$output" | grep -q "$SECRET_VALUE"
}

@test "4. Get secret value (with --show-value flag)" {
    # Ensure secret exists
    ensure_secret "$SECRET_KEY" "$SECRET_VALUE"

    # Get with showing value
    run bash -c "./conductor secret get '$SECRET_KEY' --show-value 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    # Should contain the actual value
    echo "$output" | grep -q "$SECRET_VALUE"
}

@test "5. Update secret with new value" {
    # Own key, and no read between the two writes: a read of the old value would
    # cache it on one pod, and the check below could then land on that pod.
    ./conductor secret put "$SECRET_KEY_UPDATE" "$SECRET_VALUE"

    # Update with new value
    run bash -c "./conductor secret put '$SECRET_KEY_UPDATE' '$SECRET_VALUE_UPDATED' 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "saved successfully"

    # Verify new value
    run bash -c "./conductor secret get '$SECRET_KEY_UPDATE' --show-value 2>&1"
    echo "Output: $output"
    echo "$output" | grep -q "$SECRET_VALUE_UPDATED"
    # Old value should not be present
    ! echo "$output" | grep -q "$SECRET_VALUE"
}

@test "6. Create secret using --value flag" {
    ./conductor secret delete "$SECRET_KEY_2" -y 2>/dev/null || true
    run bash -c "./conductor secret put '$SECRET_KEY_2' --value '$SECRET_VALUE' 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "saved successfully"

    # Verify value
    run bash -c "./conductor secret get '$SECRET_KEY_2' --show-value 2>&1"
    echo "$output" | grep -q "$SECRET_VALUE"
}

@test "7. Create secret from stdin" {
    # Own key, so the check reads what stdin wrote, not a value cached for another test.
    run bash -c "echo '$SECRET_VALUE' | ./conductor secret put '$SECRET_KEY_STDIN' 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "saved successfully"

    # Verify value
    run bash -c "./conductor secret get '$SECRET_KEY_STDIN' --show-value 2>&1"
    echo "$output" | grep -q "$SECRET_VALUE"
}

@test "8. List secrets (should include created secret)" {
    # Ensure secret exists
    ensure_secret "$SECRET_KEY" "$SECRET_VALUE"

    # List secrets
    run bash -c "./conductor secret list 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "$SECRET_KEY"
}

@test "9. List secrets with JSON output" {
    # Ensure secret exists
    ensure_secret "$SECRET_KEY" "$SECRET_VALUE"

    # List with JSON
    run bash -c "./conductor secret list --json 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "$SECRET_KEY"
}

@test "10. Add tags to secret" {
    # Ensure secret exists
    ensure_secret "$SECRET_KEY" "$SECRET_VALUE"

    # Add tags
    run bash -c "./conductor secret tag-add '$SECRET_KEY' --tag env:test --tag team:e2e 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "Tags added"
}

@test "11. List tags for secret" {
    # Ensure secret exists and has tags
    ensure_secret "$SECRET_KEY" "$SECRET_VALUE"
    ./conductor secret tag-add "$SECRET_KEY" --tag env:test --tag team:e2e 2>/dev/null || true

    # List tags
    run bash -c "./conductor secret tag-list '$SECRET_KEY' 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "env"
    echo "$output" | grep -q "test"
    echo "$output" | grep -q "team"
    echo "$output" | grep -q "e2e"
}

@test "12. List secrets with tags" {
    # Ensure secret exists and has tags
    ensure_secret "$SECRET_KEY" "$SECRET_VALUE"
    ./conductor secret tag-add "$SECRET_KEY" --tag env:test 2>/dev/null || true

    # List with tags
    run bash -c "./conductor secret list --with-tags 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "$SECRET_KEY"
    echo "$output" | grep -q "env:test"
}

@test "13. Delete tags from secret" {
    # Ensure secret exists and has tags
    ensure_secret "$SECRET_KEY" "$SECRET_VALUE"
    ./conductor secret tag-add "$SECRET_KEY" --tag env:test --tag team:e2e 2>/dev/null || true

    # Delete one tag
    run bash -c "./conductor secret tag-delete '$SECRET_KEY' --tag env:test 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "Tags deleted"

    # Verify tag was deleted
    run bash -c "./conductor secret tag-list '$SECRET_KEY' 2>&1"
    echo "Output: $output"
    # Should still have team tag
    echo "$output" | grep -q "team"
    # Should not have env tag
    ! echo "$output" | grep -q "env.*test"
}

@test "14. Clear local cache" {
    run bash -c "./conductor secret cache-clear --local 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "Local cache cleared successfully"
}

@test "15. Clear Redis cache" {
    run bash -c "./conductor secret cache-clear --redis 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "Redis cache cleared successfully"
}

@test "16. Clear both caches (no flags)" {
    run bash -c "./conductor secret cache-clear 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "Local cache cleared successfully"
    echo "$output" | grep -q "Redis cache cleared successfully"
}

@test "17. Delete secret" {
    # Ensure secret exists
    ensure_secret "$SECRET_KEY" "$SECRET_VALUE"

    # Delete with -y flag to skip confirmation
    run bash -c "./conductor secret delete '$SECRET_KEY' -y 2>&1"
    echo "Output: $output"
    [ "$status" -eq 0 ]
    echo "$output" | grep -q "deleted successfully"
}

@test "18. Verify deleted secret no longer exists" {
    # Own key, created and deleted with no read in between. ensure_secret would read
    # it first, which can cache it on a pod (and test 17 already deleted SECRET_KEY,
    # so a stale read there skips the create and the delete fails).
    ./conductor secret put "$SECRET_KEY_DELETE" "$SECRET_VALUE"
    ./conductor secret delete "$SECRET_KEY_DELETE" -y

    # Try to get deleted secret (should fail)
    run bash -c "./conductor secret get '$SECRET_KEY_DELETE' 2>&1"
    echo "Output: $output"
    [ "$status" -ne 0 ]
}

@test "19. Error handling - get non-existent secret" {
    # Try to get a secret that doesn't exist
    run bash -c "./conductor secret get 'non_existent_secret_xyz' 2>&1"
    echo "Output: $output"
    [ "$status" -ne 0 ]
}

@test "20. Error handling - delete non-existent secret" {
    # Try to delete a secret that doesn't exist
    run bash -c "./conductor secret delete 'non_existent_secret_xyz' -y 2>&1"
    echo "Output: $output"
    [ "$status" -ne 0 ]
}
