import { render } from "@testing-library/react";
import type { ReactNode } from "react";
import { createMemoryRouter, RouterProvider, type RouteObject } from "react-router";
import { HubIntlProvider } from "@/app/i18n/HubIntlProvider";

import { AdapterProvider } from "@/data/AdapterProvider";
import type { DockletAdapter } from "@/data/adapter";
import { createDemoAdapter } from "@/data/demo/demo-adapter";
import { TooltipProvider } from "@/shared/ui/tooltip";

/** Renders a memory router with the app providers. */
export function renderRoutes(routes: RouteObject[], initialEntries: string[] = ["/"], adapter: DockletAdapter = createDemoAdapter()) {
  const router = createMemoryRouter(routes, { initialEntries });
  const utils = render(
    <AdapterProvider adapter={adapter}>
      <HubIntlProvider>
        <TooltipProvider>
          <RouterProvider router={router} />
        </TooltipProvider>
      </HubIntlProvider>
    </AdapterProvider>,
  );
  return { ...utils, router };
}

/** Renders a component at "/" with providers; other paths render their pathname. */
export function renderWithApp(ui: ReactNode, adapter: DockletAdapter = createDemoAdapter()) {
  return renderRoutes(
    [
      { path: "/", element: ui },
      { path: "*", element: <PathProbe /> },
    ],
    ["/"],
    adapter,
  );
}

function PathProbe() {
  return <p data-testid="path">{window.location.pathname}</p>;
}
