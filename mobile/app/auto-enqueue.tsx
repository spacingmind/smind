// The Auto-enqueue screen (#1647): a guarded route in the app group (the layout entry lives in _layout.tsx),
// reached from the Inbox.

import { Stack } from 'expo-router';
import { useConnectionOrNull } from '../src/connection/ConnectionProvider';
import { AutoEnqueueScreen } from '../src/screens/AutoEnqueueScreen';

export default function AutoEnqueueRoute() {
  const ctx = useConnectionOrNull();
  if (!ctx?.conn) return null;
  return (
    <>
      <Stack.Screen options={{ title: 'Auto-enqueue' }} />
      <AutoEnqueueScreen conn={ctx.conn} />
    </>
  );
}
