// SegmentedChoice: a row of two to four equal options where exactly one is on (the Appearance screen's mode, text
// size and motion choices; web's StepGroup). A radiogroup of 44 pt radios, so it reads correctly to VoiceOver and
// TalkBack; the selected segment takes the card colour and a strong border. Colours come from tokens only.

import { useMemo } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import { AppTheme } from '../../theme';
import { useAppTheme } from '../../theme/ThemeProvider';

export function SegmentedChoice<T extends string>({
  label,
  options,
  value,
  onChange,
}: {
  /** What the group sets, for assistive technology ("Text size for code"). */
  label: string;
  options: readonly { value: T; label: string }[];
  value: T;
  onChange: (value: T) => void;
}) {
  const theme = useAppTheme();
  const styles = useMemo(() => makeStyles(theme), [theme]);
  return (
    <View style={styles.track} accessibilityRole="radiogroup" accessibilityLabel={label}>
      {options.map((o) => {
        const on = o.value === value;
        return (
          <Pressable
            key={o.value}
            accessibilityRole="radio"
            accessibilityState={{ checked: on }}
            accessibilityLabel={o.label}
            onPress={() => {
              if (!on) onChange(o.value);
            }}
            style={[styles.segment, on && styles.segmentOn]}
          >
            <Text style={[styles.text, on && styles.textOn]} numberOfLines={1}>
              {o.label}
            </Text>
          </Pressable>
        );
      })}
    </View>
  );
}

function makeStyles(theme: AppTheme) {
  return StyleSheet.create({
    track: {
      flexDirection: 'row',
      gap: theme.spacing[1],
      padding: theme.spacing[1],
      backgroundColor: theme.surfaceSubtle,
      borderWidth: 1,
      borderColor: theme.border,
      borderRadius: theme.radius.lg,
      borderCurve: 'continuous',
    },
    segment: {
      flex: 1,
      minHeight: 44,
      alignItems: 'center',
      justifyContent: 'center',
      paddingHorizontal: theme.spacing[2],
      borderRadius: theme.radius.md,
      borderCurve: 'continuous',
      borderWidth: 1,
      borderColor: 'transparent',
    },
    segmentOn: { backgroundColor: theme.card, borderColor: theme.borderStrong },
    text: { ...theme.type.label, color: theme.foregroundSubtle },
    textOn: { color: theme.foreground },
  });
}
