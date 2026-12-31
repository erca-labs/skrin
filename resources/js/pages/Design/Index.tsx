// Frames isolate <body> so Radix portals (dialogs) inherit each colour scheme.
const schemes = ['light', 'dark'] as const;

export default function Index() {
    return (
        <main className="grid lg:grid-cols-2">
            <h1 className="sr-only">Design system</h1>
            {schemes.map((scheme) => (
                <iframe
                    key={scheme}
                    title={`${scheme} mode`}
                    src={`/design/gallery?scheme=${scheme}`}
                    className="h-dvh w-full border-0"
                />
            ))}
        </main>
    );
}
