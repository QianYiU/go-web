import { usePrivateAvatar } from "./use-private-avatar";

type Props = {
	source?: string;
	name?: string;
	className: string;
};

export function PrivateAvatar({ source, name = "", className }: Props) {
	const imageUrl = usePrivateAvatar(source);
	return imageUrl ? (
		<img className={className} src={imageUrl} alt="" />
	) : (
		<span
			className={`${className} flex items-center justify-center bg-primary/10 font-semibold text-primary`}
			aria-label={name}
		>
			{name.slice(0, 1).toUpperCase()}
		</span>
	);
}
