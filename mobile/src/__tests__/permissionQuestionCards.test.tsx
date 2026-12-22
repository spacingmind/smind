// Render-tree smoke coverage for mobile QuestionCard (single, multi, text, error)
// and PermissionCard (pending, reason expanded, failed permission answer) across
// both lightTheme and darkTheme (#1069).

import type { ReactElement } from 'react';
import { act, create, type ReactTestInstance, type ReactTestRenderer } from 'react-test-renderer';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { PermissionRequestState } from '../permissionRequests';
import { QUESTION_NOTE_LABEL } from '../questionCopy';
import type { QuestionState } from '../questionRequests';
import { PermissionCard } from '../screens/task/PermissionCard';
import { QuestionCard } from '../screens/task/QuestionCard';
import { darkTheme, lightTheme } from '../theme';

// Keep Card, OutlineButton, TextButton, UiHost, QuestionCard and PermissionCard real;
// stop at the native RN / @expo/ui primitives.
vi.mock('react-native', () => ({
  Platform: { OS: 'web' },
  StyleSheet: { create: (styles: unknown) => styles },
  View: 'View',
  Text: 'Text',
  TextInput: 'TextInput',
  Pressable: 'Pressable',
}));
vi.mock('@expo/ui', () => ({
  Host: 'Host',
  Button: 'Button',
  Text: 'NativeText',
}));
vi.mock('../ui/AppIcon', () => ({ AppIcon: 'AppIcon' }));
vi.mock('../theme/ThemeProvider', () => ({ useAppTheme: () => theme }));

let theme = lightTheme;
let tree: ReactTestRenderer;

afterEach(async () => {
  await act(async () => tree?.unmount());
  vi.unstubAllGlobals();
  theme = lightTheme;
});

function renderTree(element: ReactElement) {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  act(() => {
    tree = create(element);
  });
  return tree;
}

function allText(root: ReactTestInstance): string {
  return root
    .findAll((node) => String(node.type) === 'Text' || String(node.type) === 'NativeText')
    .map((node) => (Array.isArray(node.props.children) ? node.props.children.join('') : String(node.props.children ?? '')))
    .join('\n');
}

function findTextButton(root: ReactTestInstance, label: string): ReactTestInstance {
  const textNode = root.findByProps({ children: label });
  return textNode.parent!;
}

const SINGLE_QUESTION: QuestionState = {
  runId: 'run-1',
  requestId: 'rq-single',
  status: 'pending',
  error: null,
  request: {
    source: 'ask_user',
    questions: [
      {
        id: 'db',
        header: 'Database',
        text: 'Which database should the new service use?',
        kind: 'single',
        options: [
          { id: 'pg', label: 'PostgreSQL', description: 'Managed, strong consistency.' },
          { id: 'sqlite', label: 'SQLite', description: 'Embedded, single writer.' },
        ],
      },
    ],
  },
};

const MULTI_QUESTION: QuestionState = {
  runId: 'run-1',
  requestId: 'rq-multi',
  status: 'pending',
  error: null,
  request: {
    source: 'ask_user',
    questions: [
      {
        id: 'env',
        header: 'Targets',
        text: 'Which environments should the deploy cover?',
        kind: 'multi',
        allowOther: true,
        options: [
          { id: 'dev', label: 'Development', description: 'Shared dev cluster.' },
          { id: 'stg', label: 'Staging' },
        ],
      },
    ],
  },
};

const TEXT_QUESTION: QuestionState = {
  runId: 'run-1',
  requestId: 'rq-text',
  status: 'pending',
  error: null,
  request: {
    source: 'ask_user',
    questions: [{ id: 'pkg', header: 'Package', text: 'What should the new package be called?', kind: 'text' }],
  },
};

const PENDING_PERMISSION: PermissionRequestState = {
  runId: 'run-2',
  requestId: 'perm-1',
  summary: 'Run `npm test` in /repo',
  options: [
    { id: 'allow-1', label: 'Allow', kind: 'allow_once' },
    { id: 'deny-1', label: 'Deny', kind: 'reject_once' },
  ],
  status: 'pending',
  error: null,
};

describe('mobile QuestionCard smoke (single, multi, text, error)', () => {
  it.each([lightTheme, darkTheme])('single-choice question starts unselected, enables Submit on pick, and uses $mode tokens', (palette) => {
    theme = palette;
    const onAnswer = vi.fn();
    renderTree(<QuestionCard state={SINGLE_QUESTION} onAnswer={onAnswer} />);

    expect(allText(tree.root)).toContain('Waiting for your response');
    expect(allText(tree.root)).toContain('Database');
    expect(allText(tree.root)).toContain('Choose or type an answer to submit.');

    const radios = tree.root.findAllByProps({ accessibilityRole: 'radio' });
    expect(radios).toHaveLength(2);
    expect(radios.every((r) => r.props.accessibilityState.checked === false)).toBe(true);
    expect(tree.root.findByProps({ label: 'Submit' }).props.disabled).toBe(true);

    act(() => radios[1].props.onPress());
    expect(tree.root.findAllByProps({ accessibilityRole: 'radio' })[1].props.accessibilityState.checked).toBe(true);
    expect(tree.root.findByProps({ label: 'Submit' }).props.disabled).toBe(false);

    act(() => tree.root.findByProps({ label: 'Submit' }).props.onPress());
    expect(onAnswer).toHaveBeenCalledWith('rq-single', {
      action: 'answer',
      answers: [{ questionId: 'db', optionIds: ['sqlite'] }],
    });
  });

  it.each([lightTheme, darkTheme])('multi-select question with Other submits checked options plus other text ($mode)', (palette) => {
    theme = palette;
    const onAnswer = vi.fn();
    renderTree(<QuestionCard state={MULTI_QUESTION} onAnswer={onAnswer} />);

    const boxes = tree.root.findAllByProps({ accessibilityRole: 'checkbox' });
    expect(boxes).toHaveLength(2);
    expect(tree.root.findByProps({ label: 'Submit' }).props.disabled).toBe(true);

    act(() => boxes[0].props.onPress());
    act(() => boxes[1].props.onPress());
    const otherInput = tree.root.findByProps({ placeholder: 'Type another answer…' });
    act(() => otherInput.props.onChangeText('canary eu-west'));

    act(() => tree.root.findByProps({ label: 'Submit' }).props.onPress());
    expect(onAnswer).toHaveBeenCalledWith('rq-multi', {
      action: 'answer',
      answers: [{ questionId: 'env', optionIds: ['dev', 'stg'], text: 'canary eu-west' }],
    });
  });

  it.each([lightTheme, darkTheme])('text question requires non-empty input and Decline carries note ($mode)', (palette) => {
    theme = palette;
    const onAnswer = vi.fn();
    renderTree(<QuestionCard state={TEXT_QUESTION} onAnswer={onAnswer} />);

    expect(tree.root.findByProps({ label: 'Submit' }).props.disabled).toBe(true);
    const answerInput = tree.root.findByProps({ placeholder: 'Type your answer…' });
    act(() => answerInput.props.onChangeText('billing-core'));
    expect(tree.root.findByProps({ label: 'Submit' }).props.disabled).toBe(false);

    act(() => tree.root.findByProps({ label: 'Submit' }).props.onPress());
    expect(onAnswer).toHaveBeenCalledWith('rq-text', {
      action: 'answer',
      answers: [{ questionId: 'pkg', text: 'billing-core' }],
    });

    const noteInput = tree.root.findByProps({ accessibilityLabel: QUESTION_NOTE_LABEL });
    act(() => noteInput.props.onChangeText('not now'));
    const declineBtn = tree.root.findByProps({ accessibilityLabel: 'Decline' });
    act(() => declineBtn.props.onPress());
    expect(onAnswer).toHaveBeenLastCalledWith('rq-text', { action: 'decline', note: 'not now' });
  });

  it.each([lightTheme, darkTheme])('question error state shows humanized alert, expandable raw details, and keeps form interactive ($mode)', (palette) => {
    theme = palette;
    const onAnswer = vi.fn();
    const rawError = 'run.answerQuestion: runs: question request "rq-single": question "db": unknown option "sqlite"';
    renderTree(<QuestionCard state={{ ...SINGLE_QUESTION, error: rawError }} onAnswer={onAnswer} />);

    const alert = tree.root.findByProps({ accessibilityRole: 'alert' });
    expect(allText(alert)).toContain('That choice is no longer offered. Pick again.');
    expect(allText(alert)).not.toContain('unknown option "sqlite"');

    const errorText = alert.findAll((n) => String(n.type) === 'Text')[0];
    expect(errorText.props.style.color).toBe(theme.status.danger);

    const detailsToggle = alert.findByProps({ accessibilityRole: 'button' });
    expect(detailsToggle.props.accessibilityState.expanded).toBe(false);
    act(() => detailsToggle.props.onPress());
    expect(alert.findByProps({ accessibilityRole: 'button' }).props.accessibilityState.expanded).toBe(true);
    expect(allText(alert)).toContain('unknown option "sqlite"');

    // Card remains interactive for retry after error
    const radios = tree.root.findAllByProps({ accessibilityRole: 'radio' });
    act(() => radios[0].props.onPress());
    expect(tree.root.findByProps({ label: 'Submit' }).props.disabled).toBe(false);
    act(() => tree.root.findByProps({ label: 'Submit' }).props.onPress());
    expect(onAnswer).toHaveBeenCalledWith('rq-single', {
      action: 'answer',
      answers: [{ questionId: 'db', optionIds: ['pg'] }],
    });
  });
});

describe('mobile PermissionCard smoke (pending, reason expanded, failed permission answer)', () => {
  it.each([lightTheme, darkTheme])('pending card hides reason until toggled, preserves text on collapse, and sends reason only on Deny ($mode)', (palette) => {
    theme = palette;
    const onRespond = vi.fn();
    renderTree(<PermissionCard request={PENDING_PERMISSION} onRespond={onRespond} />);

    expect(allText(tree.root)).toContain('Run `npm test` in /repo');
    expect(tree.root.findAllByProps({ accessibilityLabel: 'Reason for denying (optional)' })).toHaveLength(0);

    act(() => findTextButton(tree.root, 'Deny with reason').props.onPress());
    const reasonInput = tree.root.findByProps({ accessibilityLabel: 'Reason for denying (optional)' });
    act(() => reasonInput.props.onChangeText('Run unit tests only.'));

    act(() => findTextButton(tree.root, 'Hide reason').props.onPress());
    expect(tree.root.findAllByProps({ accessibilityLabel: 'Reason for denying (optional)' })).toHaveLength(0);

    act(() => findTextButton(tree.root, 'Deny with reason').props.onPress());
    expect(tree.root.findByProps({ accessibilityLabel: 'Reason for denying (optional)' }).props.value).toBe('Run unit tests only.');

    act(() => findTextButton(tree.root, 'Deny').props.onPress());
    expect(onRespond).toHaveBeenCalledWith('perm-1', 'deny-1', 'Run unit tests only.');

    act(() => tree.root.findByProps({ label: 'Allow' }).props.onPress());
    expect(onRespond).toHaveBeenLastCalledWith('perm-1', 'allow-1');
  });

  it.each([lightTheme, darkTheme])('failed permission answer shows inline error with danger token and keeps buttons retryable ($mode)', (palette) => {
    theme = palette;
    const onRespond = vi.fn();
    renderTree(
      <PermissionCard
        request={{ ...PENDING_PERMISSION, error: 'run.respondPermission: relay connection closed' }}
        onRespond={onRespond}
      />,
    );

    const text = allText(tree.root);
    expect(text).toContain('Could not send your answer. Try again.');
    expect(text).toContain('run.respondPermission: relay connection closed');

    const headlineNode = tree.root.findByProps({ children: 'Could not send your answer. Try again.' });
    expect(headlineNode.props.style.color).toBe(theme.status.danger);

    // Buttons remain interactive after failed answer
    act(() => tree.root.findByProps({ label: 'Allow' }).props.onPress());
    expect(onRespond).toHaveBeenCalledWith('perm-1', 'allow-1');
  });
});
