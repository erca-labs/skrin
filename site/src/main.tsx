import { createRoot, hydrateRoot } from 'react-dom/client';

import { Page } from './Page';

const root = document.getElementById('root')!;

// The built page already holds its HTML (site/build.mjs). The dev server starts from an empty root.
if (root.hasChildNodes()) {
    hydrateRoot(root, <Page />);
} else {
    createRoot(root).render(<Page />);
}
