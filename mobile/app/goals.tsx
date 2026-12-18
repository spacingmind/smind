// The Goals screen (#1575): a guarded route in the app group (the layout entry lives in _layout.tsx), reached from
// the Inbox. Read-only; its decisions are answered in the Inbox.

import { Stack, useRouter } from 'expo-router';
import { useConnectionOrNull } from '../src/connection/ConnectionProvider';
import { INBOX_HREF } from '../src/navigation/routes';
import { GoalsScreen } from '../src/screens/GoalsScreen';

export default function GoalsRoute() {
  const ctx = useConnectionOrNull();
  const router = useRouter();
  if (!ctx?.conn) return null;
  return (
    <>
      <Stack.Screen options={{ title: 'Goals' }} />
      <GoalsScreen conn={ctx.conn} onOpenInbox={() => (router.canGoBack() ? router.back() : router.replace(INBOX_HREF))} />
    </>
  );
}
