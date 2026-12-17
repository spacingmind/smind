// AutoEnqueueScreen (#1647): one switch per git workspace for auto-enqueue (#1420). It reads workspace.list and
// workspace.autoEnqueue.get, and a switch calls workspace.autoEnqueue.set at once; a refused save shows the
// daemon's message and puts the switch back. Every daemon string is drawn as plain <Text>.

import { useCallback, useEffect, useMemo, useState } from 'react';
import { RefreshControl, ScrollView, StyleSheet, Switch, Text, View } from 'react-native';
import { Workspace } from '../api';
import { fetchAutoEnqueue, fetchGitWorkspaces, setAutoEnqueue } from '../autoEnqueue/api';
import { WorkspaceAutoEnqueue } from '../autoEnqueue/types';
import { AUTO_ENQUEUE_INTRO, autoEnqueueNote } from '../autoEnqueue/view';
import { RelayConnection } from '../relay/RelayConnection';
import { useConnectionState } from '../relay/useConnectionState';
import { AppTheme } from '../theme';
import { useAppTheme } from '../theme/ThemeProvider';
import { Card } from '../ui/Card';
import { EmptyState } from '../ui/EmptyState';
import { TextButton } from '../ui/TextButton';

type Row = { workspace: Workspace; value: WorkspaceAutoEnqueue | null; error: string | null; pending: boolean };
type State = { kind: 'loading' } | { kind: 'ready'; rows: Row[] } | { kind: 'error'; message: string };

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

export function AutoEnqueueScreen({ conn }: { conn: RelayConnection }) {
  const theme = useAppTheme();
  const styles = useMemo(() => makeStyles(theme), [theme]);
  const { epoch } = useConnectionState(conn);
  const [tick, setTick] = useState(0);
  const reload = useCallback(() => setTick((t) => t + 1), []);
  const [state, setState] = useState<State>({ kind: 'loading' });

  useEffect(() => {
    let alive = true;
    fetchGitWorkspaces(conn)
      .then((workspaces) =>
        Promise.all(
          workspaces.map((workspace) =>
            fetchAutoEnqueue(conn, workspace.ID).then(
              (value): Row => ({ workspace, value, error: null, pending: false }),
              (e): Row => ({ workspace, value: null, error: message(e), pending: false }),
            ),
          ),
        ),
      )
      .then((rows) => {
        if (alive) setState({ kind: 'ready', rows });
      })
      .catch((e) => {
        if (alive) setState({ kind: 'error', message: message(e) });
      });
    return () => {
      alive = false;
    };
  }, [conn, epoch, tick]);

  const patch = useCallback((id: number, change: (r: Row) => Row) => {
    setState((s) => (s.kind === 'ready' ? { kind: 'ready', rows: s.rows.map((r) => (r.workspace.ID === id ? change(r) : r)) } : s));
  }, []);

  const toggle = useCallback(
    (row: Row, enabled: boolean) => {
      const before = row.value;
      if (!before) return;
      const id = row.workspace.ID;
      patch(id, (r) => ({ ...r, pending: true, error: null, value: { ...before, setting: { ...before.setting, enabled } } }));
      setAutoEnqueue(conn, id, enabled).then(
        (value) => patch(id, (r) => ({ ...r, value, pending: false })),
        (e) => patch(id, (r) => ({ ...r, value: before, pending: false, error: message(e) })),
      );
    },
    [conn, patch],
  );

  if (state.kind === 'loading') {
    return (
      <View style={styles.screen}>
        <Text style={styles.muted}>Loading workspaces…</Text>
      </View>
    );
  }
  if (state.kind === 'error') {
    return (
      <View style={styles.center}>
        <EmptyState title="Couldn't load the workspaces" body={state.message}>
          <TextButton label="Retry" onPress={reload} />
        </EmptyState>
      </View>
    );
  }

  return (
    <ScrollView
      style={styles.screen}
      contentInsetAdjustmentBehavior="automatic"
      contentContainerStyle={styles.content}
      refreshControl={<RefreshControl refreshing={false} onRefresh={reload} />}
    >
      <Text style={styles.muted}>{AUTO_ENQUEUE_INTRO}</Text>
      {state.rows.length === 0 ? (
        <Text style={styles.muted}>No git workspaces yet.</Text>
      ) : (
        state.rows.map((row) => (
          <Card key={row.workspace.ID} style={styles.stack}>
            <View style={styles.switchRow}>
              <View style={styles.texts}>
                <Text style={styles.label} numberOfLines={1}>
                  {row.workspace.Title || row.workspace.Path}
                </Text>
                {row.value ? <Text style={styles.muted}>{autoEnqueueNote(row.value)}</Text> : null}
              </View>
              {row.value ? (
                <Switch
                  accessibilityLabel={`Auto-enqueue for ${row.workspace.Title || row.workspace.Path}`}
                  value={row.value.setting.enabled}
                  disabled={row.pending}
                  onValueChange={(on) => toggle(row, on)}
                  trackColor={{ false: theme.secondary, true: theme.primary }}
                  thumbColor={theme.card}
                  ios_backgroundColor={theme.secondary}
                />
              ) : null}
            </View>
            {row.error !== null ? (
              <Text style={styles.danger} accessibilityRole="alert">
                {row.error}
              </Text>
            ) : null}
          </Card>
        ))
      )}
    </ScrollView>
  );
}

function makeStyles(theme: AppTheme) {
  return StyleSheet.create({
    screen: { flex: 1, backgroundColor: theme.background },
    content: { padding: theme.spacing[4], paddingBottom: theme.spacing[8], gap: theme.spacing[4] },
    center: { alignItems: 'center', justifyContent: 'center', padding: theme.spacing[4] },
    stack: { gap: theme.spacing[2] },
    switchRow: { flexDirection: 'row', alignItems: 'center', gap: theme.spacing[3] },
    texts: { flex: 1, gap: theme.spacing[1] },
    label: { ...theme.type.label, color: theme.foreground },
    muted: { ...theme.type.small, color: theme.foregroundSubtle },
    danger: { ...theme.type.small, color: theme.status.danger },
  });
}
