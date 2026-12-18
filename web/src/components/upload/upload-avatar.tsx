import { Icon } from "@/components/icon";
import { themeVars } from "@/theme/theme.css";
import { Text } from "@/ui/typography";
import { fBytes } from "@/utils/format-number";
import { Upload } from "antd";
import type { RcFile, UploadProps } from "antd/es/upload";
import { useEffect, useState } from "react";
import { StyledUploadAvatar } from "./styles";
import { beforeAvatarUpload, getBase64 } from "./utils";
import { usePrivateAvatar } from "./use-private-avatar";

interface Props extends Omit<UploadProps, "beforeUpload" | "fileList" | "onChange"> {
	value?: string;
	defaultAvatar?: string;
	file?: RcFile | null;
	onFileChange?: (file: RcFile | null) => void;
	helperText?: React.ReactElement | string;
}
export function UploadAvatar({ value, defaultAvatar = "", file, onFileChange, helperText, ...other }: Props) {
	const [internalFile, setInternalFile] = useState<RcFile | null>(null);
	const [previewUrl, setPreviewUrl] = useState("");
	const selectedFile = file === undefined ? internalFile : file;
	const privateValue = usePrivateAvatar(value);
	const imageUrl = previewUrl || privateValue || defaultAvatar;

	const [isHover, setIsHover] = useState(false);
	const handelHover = (hover: boolean) => {
		setIsHover(hover);
	};

	useEffect(() => {
		if (!selectedFile) {
			setPreviewUrl("");
			return;
		}

		let active = true;
		getBase64(selectedFile, (url) => {
			if (active) setPreviewUrl(url);
		});
		return () => {
			active = false;
		};
	}, [selectedFile]);

	const handleBeforeUpload = (nextFile: RcFile) => {
		if (!beforeAvatarUpload(nextFile)) return Upload.LIST_IGNORE;
		if (file === undefined) setInternalFile(nextFile);
		onFileChange?.(nextFile);
		return false;
	};

	const renderPreview = <img src={imageUrl} alt="" className="absolute rounded-full" />;

	const renderPlaceholder = (
		<div
			style={{
				backgroundColor: !imageUrl || isHover ? themeVars.colors.background.neutral : "transparent",
			}}
			className="absolute z-10 flex h-full w-full flex-col items-center justify-center"
		>
			<Icon icon="solar:camera-add-bold" size={32} />
			<div className="mt-1 text-xs">Upload Photo</div>
		</div>
	);

	const renderContent = (
		<div
			className="relative flex h-full w-full items-center justify-center overflow-hidden rounded-full"
			onMouseEnter={() => handelHover(true)}
			onMouseLeave={() => handelHover(false)}
		>
			{imageUrl ? renderPreview : null}
			{!imageUrl || isHover ? renderPlaceholder : null}
		</div>
	);

	const defaultHelperText = (
		<Text variant="caption" color="secondary">
			Allowed *.jpeg, *.jpg, *.png
			<br /> max size of {fBytes(2 * 1024 * 1024)}
		</Text>
	);
	const renderHelpText = <div className="text-center">{helperText || defaultHelperText}</div>;

	return (
		<StyledUploadAvatar>
			<Upload
				name="avatar"
				showUploadList={false}
				listType="picture-circle"
				className="avatar-uploader flex! items-center justify-center"
				{...other}
				accept="image/jpeg,image/png"
				beforeUpload={handleBeforeUpload}
			>
				{renderContent}
			</Upload>
			{renderHelpText}
		</StyledUploadAvatar>
	);
}
