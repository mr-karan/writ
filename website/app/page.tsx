import { Audience } from '@/components/landing/audience';
import { Commitments } from '@/components/landing/commitments';
import { Features } from '@/components/landing/features';
import { Footer } from '@/components/landing/footer';
import { Header } from '@/components/landing/header';
import { Hero } from '@/components/landing/hero';
import { Showcase } from '@/components/landing/showcase';
import { Sprawl } from '@/components/landing/sprawl';
import { Stage } from '@/components/landing/stage';
import { Tagline } from '@/components/landing/tagline';
import { TryIt } from '@/components/landing/try-it';
import { Workflow } from '@/components/landing/workflow';

export default function Home() {
  return (
    <div className="landing">
      <Header />
      <main id="main-content">
        <Hero />
        <Stage />
        <Sprawl />
        <Audience />
        <Showcase />
        <Workflow />
        <Features />
        <Tagline />
        <Commitments />
        <TryIt />
      </main>
      <Footer />
    </div>
  );
}
