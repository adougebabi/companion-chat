// Fluctlight UI Lab — dev/test only entry. It mounts real product components
// (not copies) with deterministic fixtures so Playwright Chromium can verify
// layout and interaction. It is never part of the production build.
import { createRoot } from 'react-dom/client';
import {type ComponentType} from 'react';
import '@/styles/react.css';
import { events } from './fixtures/events';
import { Gallery } from './fixtures/gallery';

const params = new URLSearchParams(location.search);
const fixture = params.get('fixture') || 'gallery';

(window as any).__uiLabEvents = events;

function GalleryFixture() {
  return (
    <div className="react-workspace replica-workspace">
      <main className="workspace-page replica-page" data-ui-lab-page>
        <Gallery component={params.get('component')} state={params.get('state')} />
      </main>
    </div>
  );
}

const fixtures: Record<string, ComponentType> = { gallery: GalleryFixture };
const Fixture = fixtures[fixture];
const host = document.getElementById('app')!;
createRoot(host).render(Fixture ? <Fixture /> : <p role="alert">未知 fixture：{fixture}</p>);
