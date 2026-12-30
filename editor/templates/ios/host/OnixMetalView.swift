import Metal
import QuartzCore
import UIKit

final class OnixMetalView: UIView, UITextViewDelegate {
    override class var layerClass: AnyClass { CAMetalLayer.self }

    private var cover: LaunchView?
    private var displayLink: CADisplayLink?
    private var started = false
    private var surfaceInstalled = false
	private let textView = UITextView(frame: CGRect(x: 0, y: 0, width: 2, height: 2))
	private var textInputConfig = UInt64.max
	private var syncingTextSelection = false

    private var metalLayer: CAMetalLayer {
        layer as! CAMetalLayer
    }

    override init(frame: CGRect) {
        super.init(frame: frame)
        configure()
    }

    required init?(coder: NSCoder) {
        super.init(coder: coder)
        configure()
    }

	deinit {
		displayLink?.invalidate()
        if surfaceInstalled {
            OnixClearMetalLayer()
        }
    }

    private func configure() {
        if __LAUNCH_ENABLED__ {
            let view = LaunchView(frame: bounds)
            addSubview(view)
            cover = view
        }
        isMultipleTouchEnabled = true
        metalLayer.device = MTLCreateSystemDefaultDevice()
        metalLayer.pixelFormat = .bgra8Unorm
        metalLayer.framebufferOnly = true
        let link = CADisplayLink(target: self, selector: #selector(drawFrame))
        link.add(to: .main, forMode: .common)
        displayLink = link
		textView.delegate = self
		textView.alpha = 0.01
		textView.autocorrectionType = .no
		textView.autocapitalizationType = .none
		textView.spellCheckingType = .no
		addSubview(textView)
		addGestureRecognizer(UILongPressGestureRecognizer(target: self, action: #selector(showTextEditMenu(_:))))
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        cover?.frame = bounds
        let scale = window?.screen.scale ?? UIScreen.main.scale
        contentScaleFactor = scale
        metalLayer.contentsScale = scale
        let width = max(Int(bounds.width * scale), 1)
        let height = max(Int(bounds.height * scale), 1)
        metalLayer.drawableSize = CGSize(width: width, height: height)
        OnixSetDevicePixelRatio(Float(scale))

        if !surfaceInstalled {
            let pointer = UInt(bitPattern: Unmanaged.passUnretained(metalLayer).toOpaque())
            OnixSetMetalLayer(pointer, Int32(width), Int32(height))
            surfaceInstalled = true
        }
        if !started {
            OnixStart(Int32(width), Int32(height))
            started = true
        } else {
            OnixResize(Int32(width), Int32(height))
        }
    }

    @objc private func drawFrame() {
        guard started, surfaceInstalled, window != nil else { return }
        if OnixUpdate() != 0, let view = cover {
            view.removeFromSuperview()
            cover = nil
        }
		syncTextInput()
    }

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {
        dispatch(touches, OnixTouchStart)
    }

    override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {
        dispatch(touches, OnixTouchMove)
    }

    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
        dispatch(touches, OnixTouchEnd)
    }

    override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent?) {
        dispatch(touches, OnixTouchEnd)
    }

    private func dispatch(_ touches: Set<UITouch>, _ callback: (Float, Float) -> Void) {
        guard let touch = touches.first else { return }
        let point = touch.location(in: self)
        callback(Float(point.x), Float(point.y))
    }

	private func syncTextInput() {
		let config = UInt64(OnixTextInputConfig())
		let active = config & 1 != 0
		if config != textInputConfig {
			textInputConfig = config
			if active {
				textView.text = initialTextInputValue()
				let kind = (config >> 2) & 3
				textView.keyboardType = kind == 1 ? .decimalPad : (kind == 2 ? .numbersAndPunctuation : .default)
				textView.returnKeyType = config & 2 != 0 ? .default : .done
				textView.becomeFirstResponder()
			} else {
				textView.resignFirstResponder()
			}
		}
		guard active else { return }
		let start = utf16Offset(in: textView.text ?? "", codePoints: Int(OnixTextInputSelectionStart()))
		let end = utf16Offset(in: textView.text ?? "", codePoints: Int(OnixTextInputSelectionEnd()))
		let range = NSRange(location: min(start, end), length: abs(end - start))
		if textView.selectedRange != range {
			syncingTextSelection = true
			textView.selectedRange = range
			syncingTextSelection = false
		}
	}

	@objc private func showTextEditMenu(_ gesture: UILongPressGestureRecognizer) {
		guard gesture.state == .began, textInputConfig & 1 != 0 else { return }
		textView.becomeFirstResponder()
		let point = gesture.location(in: self)
		UIMenuController.shared.showMenu(from: textView, rect: CGRect(origin: point, size: CGSize(width: 1, height: 1)))
	}

	private func initialTextInputValue() -> String {
		let length = Int(OnixTextInputValue(nil, 0))
		guard length > 0 else { return "" }
		var buffer = [CChar](repeating: 0, count: length + 1)
		buffer.withUnsafeMutableBufferPointer { pointer in
			_ = OnixTextInputValue(pointer.baseAddress, Int32(pointer.count))
		}
		return String(cString: buffer)
	}

	func textViewDidChangeSelection(_ textView: UITextView) {
		guard !syncingTextSelection, textInputConfig & 1 != 0 else { return }
		let value = textView.text ?? ""
		let start = codePointOffset(in: value, utf16Offset: textView.selectedRange.location)
		let end = codePointOffset(in: value, utf16Offset: textView.selectedRange.location + textView.selectedRange.length)
		OnixTextSelection(textInputConfig, Int32(start), Int32(end))
	}

	func textView(_ textView: UITextView, shouldChangeTextIn range: NSRange, replacementText text: String) -> Bool {
		syncingTextSelection = true
		DispatchQueue.main.async { [weak self] in self?.syncingTextSelection = false }
		let value = textView.text ?? ""
		let start = codePointOffset(in: value, utf16Offset: range.location)
		let end = codePointOffset(in: value, utf16Offset: range.location + range.length)
		OnixTextSelection(textInputConfig, Int32(start), Int32(end))
		if text == "\n" && textInputConfig & 2 == 0 {
			OnixTextCommand(textInputConfig, 2)
			return false
		}
		if text.isEmpty {
			OnixTextCommand(textInputConfig, 1)
			return true
		}
		text.withCString { OnixTextInput(textInputConfig, $0) }
		return true
	}

	private func codePointOffset(in value: String, utf16Offset: Int) -> Int {
		let utf16 = value.utf16
		let index = utf16.index(utf16.startIndex, offsetBy: max(0, min(utf16Offset, utf16.count)))
		return String(decoding: utf16[..<index], as: UTF16.self).count
	}

	private func utf16Offset(in value: String, codePoints: Int) -> Int {
		let index = value.index(value.startIndex, offsetBy: max(0, min(codePoints, value.count)))
		return value[..<index].utf16.count
	}
}

// The view stays above the Metal layer until a game frame was submitted.
private final class LaunchView: UIView {
    private let logo = UIImageView(image: UIImage(named: "launch_logo"))
    private let backdrop = UIImageView(image: UIImage(named: "launch_background"))
    private let spinner = UIActivityIndicatorView(style: .medium)
    private let track = UIView()
    private let thumb = UIView()

    private static func color(_ value: UInt32) -> UIColor {
        UIColor(red: CGFloat((value >> 16) & 255) / 255,
                green: CGFloat((value >> 8) & 255) / 255,
                blue: CGFloat(value & 255) / 255,
                alpha: CGFloat(value >> 24) / 255)
    }

    override init(frame: CGRect) {
        super.init(frame: frame)
        backgroundColor = LaunchView.color(__LAUNCH_BG__)
        backdrop.contentMode = "__LAUNCH_FIT__" == "cover" ? .scaleAspectFill :
            ("__LAUNCH_FIT__" == "contain" ? .scaleAspectFit : .scaleToFill)
        backdrop.clipsToBounds = true
        logo.contentMode = .scaleAspectFit
        addSubview(backdrop)
        addSubview(logo)
        spinner.color = LaunchView.color(__LAUNCH_INK__)
        addSubview(spinner)
        track.backgroundColor = LaunchView.color(__LAUNCH_TRACK__)
        thumb.backgroundColor = spinner.color
        track.isHidden = true
        track.addSubview(thumb)
        addSubview(track)
        DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(__LAUNCH_DELAY__)) { [weak self] in
            guard let self else { return }
            if "__LAUNCH_STYLE__" == "bar" {
                self.track.isHidden = false
                self.setNeedsLayout()
            } else if "__LAUNCH_STYLE__" == "spinner" {
                self.spinner.startAnimating()
            }
        }
    }

    required init?(coder: NSCoder) { fatalError("Use init(frame:)") }

    override func layoutSubviews() {
        super.layoutSubviews()
        backdrop.frame = bounds
        let size = min(bounds.width, bounds.height)
        let side = size * __LAUNCH_SCALE__
        logo.bounds.size = CGSize(width: side, height: side)
        logo.center = CGPoint(x: bounds.midX, y: bounds.midY)
        let y = logo.image == nil ? bounds.midY : min(bounds.height * 0.92, logo.frame.maxY + size * 0.075)
        spinner.center = CGPoint(x: bounds.midX, y: y)
        track.bounds.size = CGSize(width: size * 0.32, height: max(2, size * 0.006))
        track.center = spinner.center
        thumb.frame = CGRect(x: 0, y: 0, width: track.bounds.width / 4, height: track.bounds.height)
        if !track.isHidden {
            let slide = CABasicAnimation(keyPath: "transform.translation.x")
            slide.fromValue = 0
            slide.toValue = track.bounds.width - thumb.bounds.width
            slide.duration = 0.65
            slide.autoreverses = true
            slide.repeatCount = .infinity
            thumb.layer.add(slide, forKey: "loading")
        }
    }
}
