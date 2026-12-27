package com.syyhunfhds.antigravitydashboard;

/**
 * Persistence contract for cached team usage snapshots.
 */
public interface SnapshotStore {
    String load(String groupKey);
    void save(String groupKey, String json);
    void clearAll();
}
