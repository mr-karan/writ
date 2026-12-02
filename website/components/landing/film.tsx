import { film } from '@/lib/landing';

/** The launch video. It loads only when played, and its captions are burned in. */
export function Film() {
  return (
    <section className="sec sec-film" aria-label={film.title}>
      <div className="wrap">
        <video className="film" controls preload="none" poster="/video/writ-launch.webp" width={1280} height={720} aria-label={film.label}>
          <source src="/video/writ-launch.mp4" type="video/mp4" />
        </video>
      </div>
    </section>
  );
}
