// GoalsScreen (#1575): the Human's root goals, read-only. Each card shows the state, deadline, progress (the newest
// criteria result), spend and the decisions waiting on the Human, with each open question. Decisions are answered in
// the Inbox, which this screen leads back to. Every daemon string is drawn as plain <Text>.

import { useCallback, useEffect, useMemo, useState } from 'react';
import { RefreshControl, ScrollView, StyleSheet, Text, View } from 'react-native';
import { fetchGoalRows } from '../goals/api';
import { GoalRow } from '../goals/types';
import { GOALS_INTRO, goalFacts, waitingText } from '../goals/view';
import { RelayConnection } from '../relay/RelayConnection';
import { useConnectionState } from '../relay/useConnectionState';
import { AppTheme } from '../theme';
import { useAppTheme } from '../theme/ThemeProvider';
import { Card } from '../ui/Card';
import { EmptyState } from '../ui/EmptyState';
import { TextButton } from '../ui/TextButton';

type State = { kind: 'loading' } | { kind: 'ready'; rows: GoalRow[] } | { kind: 'error'; message: string };

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

export function GoalsScreen({ conn, onOpenInbox }: { conn: RelayConnection; onOpenInbox: () => void }) {
  const theme = useAppTheme();
  const styles = useMemo(() => makeStyles(theme), [theme]);
  const { epoch } = useConnectionState(conn);
  const [tick, setTick] = useState(0);
  const reload = useCallback(() => setTick((t) => t + 1), []);
  const [state, setState] = useState<State>({ kind: 'loading' });

  useEffect(() => {
    let alive = true;
    fetchGoalRows(conn).then(
      (rows) => {
        if (alive) setState({ kind: 'ready', rows });
      },
      (e) => {
        if (alive) setState({ kind: 'error', message: message(e) });
      },
    );
    return () => {
      alive = false;
    };
  }, [conn, epoch, tick]);

  if (state.kind === 'loading') {
    return (
      <View style={styles.screen}>
        <Text style={styles.muted}>Loading goals…</Text>
      </View>
    );
  }
  if (state.kind === 'error') {
    return (
      <View style={styles.center}>
        <EmptyState title="Couldn't load the goals" body={state.message}>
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
      <Text style={styles.muted}>{GOALS_INTRO}</Text>
      {state.rows.length === 0 ? (
        <Text style={styles.muted}>No goals yet. Create one on the web or desktop app.</Text>
      ) : (
        state.rows.map((row) => {
          const waiting = waitingText(row);
          return (
            <Card key={row.goal.id} style={styles.stack}>
              <Text style={styles.label}>{row.goal.title}</Text>
              <Text style={styles.muted}>{goalFacts(row)}</Text>
              {waiting ? <Text style={styles.warning}>{waiting}</Text> : null}
              {row.decisions.map((d) => (
                <Text key={d.id} style={styles.body}>
                  {d.question}
                </Text>
              ))}
              {waiting ? <TextButton label="Answer in the Inbox" onPress={onOpenInbox} /> : null}
            </Card>
          );
        })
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
    label: { ...theme.type.label, color: theme.foreground },
    body: { ...theme.type.small, color: theme.foreground },
    muted: { ...theme.type.small, color: theme.foregroundSubtle },
    warning: { ...theme.type.small, color: theme.status.warning },
  });
}
