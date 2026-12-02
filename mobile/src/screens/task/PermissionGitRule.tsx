// PermissionGitRule: quiet "why am I being asked" block for a git/gh approval rule on the mobile permission card.
// Mirrors web's GitRuleView (permission-detail.tsx): rule line, parsed command in a bordered scrollable monospace box,
// optional remote/branch target, capped staged-file list for commits, and optional unparsed-command note.
// Display only; every daemon string is drawn as plain <Text>.

import { useMemo } from 'react';
import { ScrollView, StyleSheet, Text, View } from 'react-native';
import { gitRuleView } from '../../permissionCardView';
import type { PermissionDetail } from '../../permissionRequests';
import { AppTheme } from '../../theme';
import { useAppTheme } from '../../theme/ThemeProvider';
import { AppIcon } from '../../ui/AppIcon';

export function PermissionGitRule({ detail }: { detail: PermissionDetail | undefined }) {
  const theme = useAppTheme();
  const styles = useMemo(() => makeStyles(theme), [theme]);
  const view = gitRuleView(detail);
  if (view === null) return null;

  return (
    <View style={styles.column} testID="permission-git-rule">
      <View style={styles.titleRow}>
        <AppIcon name="lock" size={14} color={theme.foregroundSubtle} />
        <Text style={styles.muted} testID="permission-git-rule-label">
          {view.ruleLine}
        </Text>
      </View>
      <View accessibilityLabel="Git command to run" style={styles.box}>
        <ScrollView nestedScrollEnabled>
          <Text style={styles.mono} selectable testID="permission-git-rule-command">
            {view.command}
          </Text>
        </ScrollView>
      </View>
      {view.targetLine !== null ? (
        <Text style={styles.muted} selectable testID="permission-git-rule-target">
          {view.targetLine}
        </Text>
      ) : null}
      {view.stagedFiles.length > 0 ? (
        <View style={styles.stagedList} testID="permission-git-rule-staged">
          {view.stagedFiles.map((file) => (
            <Text key={file} style={styles.stagedFile} numberOfLines={1} ellipsizeMode="middle" selectable>
              {file}
            </Text>
          ))}
          {view.stagedMore > 0 ? <Text style={styles.muted}>{`+${view.stagedMore} more`}</Text> : null}
        </View>
      ) : null}
      {view.note !== null ? (
        <Text style={styles.muted} testID="permission-git-rule-note">
          {view.note}
        </Text>
      ) : null}
    </View>
  );
}

function makeStyles(theme: AppTheme) {
  return StyleSheet.create({
    column: { gap: theme.spacing[2] },
    titleRow: { flexDirection: 'row', flexWrap: 'wrap', alignItems: 'center', gap: theme.spacing[1.5] },
    muted: { ...theme.type.small, color: theme.foregroundSubtle, flexShrink: 1 },
    box: {
      borderWidth: 1,
      borderColor: theme.border,
      borderRadius: theme.radius.xl,
      borderCurve: 'continuous',
      backgroundColor: theme.surfaceSubtle,
      padding: theme.spacing[2],
      maxHeight: 160,
    },
    mono: { ...theme.type.mono, color: theme.foreground, flexShrink: 1 },
    stagedList: { gap: theme.spacing[0.5] },
    stagedFile: { ...theme.type.mono, color: theme.foreground },
  });
}
