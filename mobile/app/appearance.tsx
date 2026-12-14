// The Appearance settings screen (issue #1163): a route in the app group (the layout entry lives in _layout.tsx),
// opened from the Connection sheet's Appearance row. Local to this device: it needs no daemon call.

import { Stack } from 'expo-router';
import { AppearanceScreen } from '../src/screens/AppearanceScreen';

export default function AppearanceRoute() {
  return (
    <>
      <Stack.Screen options={{ title: 'Appearance' }} />
      <AppearanceScreen />
    </>
  );
}
