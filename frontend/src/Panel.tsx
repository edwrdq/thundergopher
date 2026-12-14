type PanelProps = {
    label: string;
    area: string;
    children?: React.ReactNode;
};

export default function Panel({ label, area, children }: PanelProps) {
    return (
        <section className="panel" data-label={label} style={{ gridArea: area }}>
            <div className="panel-body">{children}</div>
        </section>
    );
}