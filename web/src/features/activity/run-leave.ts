// Source: docklet-next/issues/764
// Revision: 49bea7e11202368e53f94e3eeb2caeaad1d0ee3f
// Retrieved: 2026-12-04
// License: Apache-2.0
// Deviations: Original leave callback for links that open a stack tab from a run view.

import { createContext } from "react";
import { activityStore } from "./activity-store";

/** Leaves the run view for a stack tab. The action dialog provides its own close (command feedback
 * included); elsewhere only the activity centre may cover the page. */
export const RunLeaveContext = createContext<() => void>(() => activityStore.set((s) => ({ ...s, open: false })));
